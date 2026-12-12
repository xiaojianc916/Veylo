package wasm

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"

	sdk "veylo/sdk/api"
)

const (
	DefaultMaxMemoryPages = 4096
	DefaultTimeout        = 5 * time.Second
	MaxResult             = 4 << 20
	MaxRequest            = 1 << 20
)

type PluginError struct {
	Fn      string
	Message string
}

func (e *PluginError) Error() string { return e.Message }

func (e *PluginError) PluginError() bool { return true }

type Host interface {
	Handle(ctx context.Context, id, fn string, req []byte) ([]byte, error)
}

type Options struct {
	CacheDir       string
	MaxMemoryPages uint32
	Timeout        time.Duration
}

type Runtime struct {
	opts  Options
	cache wazero.CompilationCache
}

func New(o Options) (*Runtime, error) {
	if o.MaxMemoryPages == 0 {
		o.MaxMemoryPages = DefaultMaxMemoryPages
	}
	if o.Timeout == 0 {
		o.Timeout = DefaultTimeout
	}
	r := &Runtime{opts: o}
	if o.CacheDir != "" {
		if err := os.MkdirAll(o.CacheDir, 0o755); err != nil {
			return nil, fmt.Errorf("wasm cache: %w", err)
		}
		cache, err := wazero.NewCompilationCacheWithDir(o.CacheDir)
		if err != nil {
			return nil, fmt.Errorf("wasm cache: %w", err)
		}
		r.cache = cache
	}
	return r, nil
}

func (r *Runtime) Close() error {
	if r.cache == nil {
		return nil
	}
	return r.cache.Close(context.Background())
}

func Hash(bin []byte) string {
	sum := sha256.Sum256(bin)
	return hex.EncodeToString(sum[:])
}

type Instance struct {
	id        string
	rt        wazero.Runtime
	mod       api.Module
	host      Host
	resultPtr uint32
	resultCap uint32
	timeout   time.Duration
	mu        sync.Mutex
	// broken marks an instance whose module was closed by a deadline or a
	// trap; the host must recreate it before the next call.
	broken bool
}

func (r *Runtime) Instantiate(ctx context.Context, id string, bin []byte, host Host) (*Instance, error) {
	if len(bin) == 0 {
		return nil, fmt.Errorf("plugin %s: empty wasm module", id)
	}
	cfg := wazero.NewRuntimeConfig().
		WithMemoryLimitPages(r.opts.MaxMemoryPages).
		WithCloseOnContextDone(true)
	if r.cache != nil {
		cfg = cfg.WithCompilationCache(r.cache)
	}
	rt := wazero.NewRuntimeWithConfig(ctx, cfg)
	in := &Instance{id: id, rt: rt, host: host, timeout: r.opts.Timeout}

	fail := func(err error) (*Instance, error) {
		rt.Close(context.Background())
		return nil, fmt.Errorf("plugin %s: %w", id, err)
	}

	if _, err := wasi_snapshot_preview1.Instantiate(ctx, rt); err != nil {
		return fail(fmt.Errorf("wasi: %w", err))
	}
	builder := rt.NewHostModuleBuilder(sdk.HostModule)
	for _, name := range sdk.HostFunctions {
		fn := name
		builder.NewFunctionBuilder().
			WithFunc(func(ctx context.Context, m api.Module, ptr, n uint32) uint64 {
				return in.hostCall(ctx, m, fn, ptr, n)
			}).
			Export(fn)
	}
	if _, err := builder.Instantiate(ctx); err != nil {
		return fail(fmt.Errorf("host functions: %w", err))
	}

	compiled, err := rt.CompileModule(ctx, bin)
	if err != nil {
		return fail(fmt.Errorf("compile: %w", err))
	}
	mod, err := rt.InstantiateModule(ctx, compiled, wazero.NewModuleConfig().
		WithName(id).
		WithStartFunctions().
		WithSysNanotime())
	if err != nil {
		return fail(fmt.Errorf("instantiate: %w", err))
	}
	in.mod = mod
	if init := mod.ExportedFunction("_initialize"); init != nil {
		if _, err := init.Call(ctx); err != nil {
			return fail(fmt.Errorf("initialize: %w", err))
		}
	}

	abi := mod.ExportedFunction(sdk.ExportABI)
	if abi == nil {
		return fail(errors.New("module does not export the plugin ABI; build it with -buildmode=c-shared for wasip1"))
	}
	res, err := abi.Call(ctx)
	if err != nil {
		return fail(fmt.Errorf("abi: %w", err))
	}
	if got := uint32(res[0]); got != sdk.Version {
		return fail(fmt.Errorf("plugin ABI is %d; this host implements %d", got, sdk.Version))
	}

	hostResult := mod.ExportedFunction(sdk.ExportHostResult)
	if hostResult == nil {
		return fail(errors.New("module does not export veylo_host_result"))
	}
	res, err = hostResult.Call(ctx)
	if err != nil {
		return fail(fmt.Errorf("host result buffer: %w", err))
	}
	in.resultPtr, in.resultCap = uint32(res[0]>>32), uint32(res[0])
	if in.resultCap == 0 {
		return fail(errors.New("host result buffer is empty"))
	}

	if init := mod.ExportedFunction(sdk.ExportInit); init != nil {
		res, err := init.Call(ctx)
		if err != nil {
			return fail(fmt.Errorf("init: %w", err))
		}
		status, n := uint32(res[0]>>32), uint32(res[0])
		if status != 0 {
			body, _ := mod.Memory().Read(in.resultPtr, n)
			return fail(fmt.Errorf("init: %s", errorText(body)))
		}
	}
	return in, nil
}

func (i *Instance) ID() string { return i.id }

func (i *Instance) Broken() bool {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.broken
}

func (i *Instance) Close() error {
	i.mu.Lock()
	i.broken = true
	i.mu.Unlock()
	return i.rt.Close(context.Background())
}

func (i *Instance) Invoke(ctx context.Context, fn string, req, out any) error {
	body, err := i.Call(ctx, fn, req)
	if err != nil {
		return err
	}
	if out == nil || len(body) == 0 {
		return nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("plugin %s: decode %s result: %w", i.id, fn, err)
	}
	return nil
}

func (i *Instance) Call(ctx context.Context, fn string, req any) ([]byte, error) {
	i.mu.Lock()
	if i.broken {
		i.mu.Unlock()
		return nil, fmt.Errorf("plugin %s: instance is closed", i.id)
	}
	i.mu.Unlock()
	if _, ok := invokeAllowed(fn); !ok {
		return nil, fmt.Errorf("plugin %s: %q is not an ABI function", i.id, fn)
	}
	var body []byte
	if req != nil {
		body, _ = json.Marshal(req)
	}
	if len(body) > MaxRequest {
		return nil, fmt.Errorf("plugin %s: request of %d bytes exceeds %d", i.id, len(body), MaxRequest)
	}
	ctx, cancel := context.WithTimeout(ctx, i.timeout)
	defer cancel()

	alloc, data, free := i.mod.ExportedFunction(sdk.ExportAlloc), i.mod.ExportedFunction(sdk.ExportData), i.mod.ExportedFunction(sdk.ExportFree)
	invoke := i.mod.ExportedFunction(sdk.ExportInvoke)
	if alloc == nil || data == nil || invoke == nil {
		return nil, fmt.Errorf("plugin %s: incomplete ABI exports", i.id)
	}

	fnHandle, err := i.writeBuffer(ctx, alloc, data, []byte(fn))
	if err != nil {
		return nil, err
	}
	reqHandle, err := i.writeBuffer(ctx, alloc, data, body)
	if err != nil {
		i.release(ctx, free, fnHandle)
		return nil, err
	}
	defer i.release(ctx, free, reqHandle)
	defer i.release(ctx, free, fnHandle)

	res, err := invoke.Call(ctx, uint64(fnHandle), uint64(reqHandle))
	if err != nil {
		i.markBroken()
		return nil, fmt.Errorf("plugin %s: %s: %w", i.id, fn, err)
	}
	status, outHandle := uint32(res[0]>>32), uint32(res[0])
	outBytes, err := i.readBuffer(ctx, data, outHandle)
	if err != nil {
		i.markBroken()
		return nil, err
	}
	i.release(ctx, free, outHandle)
	switch status {
	case 0:
	case 1:
		return nil, &PluginError{Fn: fn, Message: errorText(outBytes)}
	case 2:
		return nil, &PluginError{Fn: fn, Message: fmt.Sprintf("plugin %s does not implement %s", i.id, fn)}
	default:
		i.markBroken()
		return nil, fmt.Errorf("plugin %s: %s returned status %d", i.id, fn, status)
	}
	if len(outBytes) > MaxResult {
		return nil, fmt.Errorf("plugin %s: %s result of %d bytes exceeds %d", i.id, fn, len(outBytes), MaxResult)
	}
	return outBytes, nil
}

func (i *Instance) writeBuffer(ctx context.Context, alloc, data api.Function, b []byte) (uint32, error) {
	if len(b) == 0 {
		return 0, nil
	}
	res, err := alloc.Call(ctx, uint64(len(b)))
	if err != nil {
		i.markBroken()
		return 0, fmt.Errorf("plugin %s: alloc: %w", i.id, err)
	}
	handle := uint32(res[0])
	if handle == 0 {
		return 0, fmt.Errorf("plugin %s: alloc returned no handle", i.id)
	}
	packed, err := data.Call(ctx, uint64(handle))
	if err != nil {
		i.markBroken()
		return 0, fmt.Errorf("plugin %s: data: %w", i.id, err)
	}
	ptr, n := uint32(packed[0]>>32), uint32(packed[0])
	if n < uint32(len(b)) {
		return 0, fmt.Errorf("plugin %s: alloc returned %d bytes for %d", i.id, n, len(b))
	}
	if !i.mod.Memory().Write(ptr, b) {
		return 0, fmt.Errorf("plugin %s: cannot write plugin memory", i.id)
	}
	return handle, nil
}

func (i *Instance) readBuffer(ctx context.Context, data api.Function, handle uint32) ([]byte, error) {
	if handle == 0 {
		return nil, nil
	}
	packed, err := data.Call(ctx, uint64(handle))
	if err != nil {
		return nil, fmt.Errorf("plugin %s: data: %w", i.id, err)
	}
	ptr, n := uint32(packed[0]>>32), uint32(packed[0])
	if n > MaxResult {
		return nil, fmt.Errorf("plugin %s: result of %d bytes exceeds %d", i.id, n, MaxResult)
	}
	b, ok := i.mod.Memory().Read(ptr, n)
	if !ok {
		return nil, fmt.Errorf("plugin %s: cannot read plugin memory", i.id)
	}
	return append([]byte(nil), b...), nil
}

func (i *Instance) release(ctx context.Context, free api.Function, handle uint32) {
	if free == nil || handle == 0 {
		return
	}
	_, _ = free.Call(ctx, uint64(handle))
}

func (i *Instance) markBroken() {
	i.mu.Lock()
	i.broken = true
	i.mu.Unlock()
}

func (i *Instance) hostCall(ctx context.Context, m api.Module, fn string, ptr, n uint32) (ret uint64) {
	defer func() {
		if r := recover(); r != nil {
			ret = i.writeHostError(fmt.Errorf("host function %s panicked: %v", fn, r))
		}
	}()
	req, ok := m.Memory().Read(ptr, n)
	if !ok {
		return i.writeHostError(fmt.Errorf("%s: cannot read request", fn))
	}
	if i.host == nil {
		return i.writeHostError(fmt.Errorf("%s: no host is attached", fn))
	}
	out, err := i.host.Handle(ctx, i.id, fn, append([]byte(nil), req...))
	if err != nil {
		return i.writeHostError(err)
	}
	if len(out) > int(i.resultCap) {
		return packStatus(2, 0)
	}
	if !m.Memory().Write(i.resultPtr, out) {
		return i.writeHostError(fmt.Errorf("%s: cannot write result", fn))
	}
	return packStatus(0, uint32(len(out)))
}

func (i *Instance) writeHostError(err error) uint64 {
	body, _ := json.Marshal(sdk.Error{Error: err.Error()})
	if i.mod == nil || i.resultPtr == 0 {
		return packStatus(1, 0)
	}
	if len(body) > int(i.resultCap) {
		body = body[:i.resultCap]
	}
	i.mod.Memory().Write(i.resultPtr, body)
	return packStatus(1, uint32(len(body)))
}

func packStatus(status, n uint32) uint64 { return uint64(status)<<32 | uint64(n) }

func errorText(body []byte) string {
	var e sdk.Error
	if json.Unmarshal(body, &e) == nil && e.Error != "" {
		return e.Error
	}
	text := strings.TrimSpace(string(body))
	if text == "" {
		return "no detail"
	}
	return text
}

func invokeAllowed(fn string) (string, bool) {
	for _, want := range sdk.InvokeFunctions {
		if fn == want {
			return fn, true
		}
	}
	return "", false
}
