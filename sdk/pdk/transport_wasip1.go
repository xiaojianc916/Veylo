//go:build wasip1

package pdk

import (
	"encoding/json"
	"fmt"
	"sync"
	"unsafe"

	"veylo/sdk/api"
)

// Host imports. Each call passes a request as (ptr,len) into plugin memory and
// returns (status<<32)|len, where the result bytes land in hostResult.
//
//go:wasmimport veylo_v1 log
func hostLog(ptr, n uint32) uint64

//go:wasmimport veylo_v1 kv_get
func hostKVGet(ptr, n uint32) uint64

//go:wasmimport veylo_v1 kv_set
func hostKVSet(ptr, n uint32) uint64

//go:wasmimport veylo_v1 kv_delete
func hostKVDelete(ptr, n uint32) uint64

//go:wasmimport veylo_v1 kv_list
func hostKVList(ptr, n uint32) uint64

//go:wasmimport veylo_v1 secret_get
func hostSecretGet(ptr, n uint32) uint64

//go:wasmimport veylo_v1 fs_read
func hostFSRead(ptr, n uint32) uint64

//go:wasmimport veylo_v1 fs_write
func hostFSWrite(ptr, n uint32) uint64

//go:wasmimport veylo_v1 http_fetch
func hostHTTPFetch(ptr, n uint32) uint64

//go:wasmimport veylo_v1 sessions_list
func hostSessionsList(ptr, n uint32) uint64

//go:wasmimport veylo_v1 sessions_get
func hostSessionsGet(ptr, n uint32) uint64

//go:wasmimport veylo_v1 sessions_send
func hostSessionsSend(ptr, n uint32) uint64

//go:wasmimport veylo_v1 notify
func hostNotify(ptr, n uint32) uint64

//go:wasmimport veylo_v1 panel_invalidate
func hostPanelInvalidate(ptr, n uint32) uint64

//go:wasmimport veylo_v1 emit
func hostEmit(ptr, n uint32) uint64

// hostFuncs maps a host function name to its import. The registry lives in a
// function so a plugin cannot mutate it.
func hostFuncs() map[string]func(ptr, n uint32) uint64 {
	return map[string]func(ptr, n uint32) uint64{
		api.HostLog:             hostLog,
		api.HostKVGet:           hostKVGet,
		api.HostKVSet:           hostKVSet,
		api.HostKVDelete:        hostKVDelete,
		api.HostKVList:          hostKVList,
		api.HostSecretGet:       hostSecretGet,
		api.HostFSRead:          hostFSRead,
		api.HostFSWrite:         hostFSWrite,
		api.HostHTTPFetch:       hostHTTPFetch,
		api.HostSessionsList:    hostSessionsList,
		api.HostSessionsGet:     hostSessionsGet,
		api.HostSessionsSend:    hostSessionsSend,
		api.HostNotify:          hostNotify,
		api.HostPanelInvalidate: hostPanelInvalidate,
		api.HostEmit:            hostEmit,
	}
}

// hostResult is the buffer host functions write into. It is package state, so
// it stays alive and its address stays valid for the life of the instance.
var hostResult = make([]byte, api.HostResultCap)

// handles keeps every live buffer. A Go slice's address is not enough: only a
// reference in the table keeps the bytes from being collected while the host
// holds the handle.
var handles = struct {
	mu   sync.Mutex
	next uint32
	m    map[uint32][]byte
}{next: 1, m: map[uint32][]byte{}}

// retain stores b and returns its handle.
func retain(b []byte) uint32 {
	handles.mu.Lock()
	defer handles.mu.Unlock()
	h := handles.next
	handles.next++
	handles.m[h] = b
	return h
}

// lookup returns the buffer behind a handle.
func lookup(h uint32) ([]byte, bool) {
	handles.mu.Lock()
	defer handles.mu.Unlock()
	b, ok := handles.m[h]
	return b, ok
}

// pack joins two 32-bit values into the ABI's u64.
func pack(hi, lo uint32) uint64 { return uint64(hi)<<32 | uint64(lo) }

// unpack splits one.
func unpack(v uint64) (hi, lo uint32) { return uint32(v >> 32), uint32(v) }

// bytesAt views n bytes at ptr without copying. The caller must keep the
// underlying memory alive, which is true inside one host call.
func bytesAt(ptr, n uint32) []byte {
	if n == 0 {
		return nil
	}
	return unsafe.Slice((*byte)(unsafe.Pointer(uintptr(ptr))), n)
}

// hostCall implements the transport for host functions.
func hostCall(name string, in []byte) ([]byte, error) {
	fn, ok := hostFuncs()[name]
	if !ok {
		return nil, fmt.Errorf("unknown host function %q", name)
	}
	var ptr uint32
	if len(in) > 0 {
		ptr = uint32(uintptr(unsafe.Pointer(&in[0])))
	}
	status, n := unpack(fn(ptr, uint32(len(in))))
	switch status {
	case 0:
	case 1:
		var e api.Error
		_ = json.Unmarshal(hostResult[:n], &e)
		if e.Error == "" {
			e.Error = name + " failed"
		}
		return nil, fmt.Errorf("%s", e.Error)
	case 2:
		return nil, fmt.Errorf("%s: result exceeds %d bytes", name, api.HostResultCap)
	default:
		return nil, fmt.Errorf("%s: host status %d", name, status)
	}
	out := make([]byte, n)
	copy(out, hostResult[:n])
	return out, nil
}

//go:wasmexport veylo_abi
func exportABI() uint32 { return api.Version }

//go:wasmexport veylo_init
func exportInit() uint64 {
	if !registered() {
		return failBuffer(fmt.Errorf("no handlers registered: register them in package initialization, main does not run in a reactor module"))
	}
	return pack(0, 0)
}

//go:wasmexport veylo_alloc
func exportAlloc(n uint32) uint32 { return retain(make([]byte, n)) }

//go:wasmexport veylo_free
func exportFree(h uint32) {
	handles.mu.Lock()
	delete(handles.m, h)
	handles.mu.Unlock()
}

//go:wasmexport veylo_data
func exportData(h uint32) uint64 {
	b, ok := lookup(h)
	if !ok || len(b) == 0 {
		return 0
	}
	return pack(uint32(uintptr(unsafe.Pointer(&b[0]))), uint32(len(b)))
}

//go:wasmexport veylo_host_result
func exportHostResult() uint64 {
	return pack(uint32(uintptr(unsafe.Pointer(&hostResult[0]))), uint32(len(hostResult)))
}

//go:wasmexport veylo_invoke
func exportInvoke(fnHandle, argHandle uint32) uint64 {
	name, _ := lookup(fnHandle)
	args, _ := lookup(argHandle)
	out, err := Invoke(string(name), args)
	if err != nil {
		return failHandle(err)
	}
	return pack(0, retain(out))
}

// ok packs a successful result: status 0 and the body handle.
func ok(body []byte) uint64 { return pack(0, retain(body)) }

// failHandle returns an invoke failure: status 1 and a handle to the error JSON.
func failHandle(err error) uint64 {
	return pack(1, retain(mustError(err)))
}

// failBuffer writes the error JSON into the host-result buffer and returns
// status 1 with its length, the shape a host function uses. veylo_init and the
// host functions share it; only veylo_invoke returns a handle.
func failBuffer(err error) uint64 {
	n := copy(hostResult, mustError(err))
	return pack(1, uint32(n))
}

// mustError marshals an api.Error.
func mustError(err error) []byte {
	body, _ := json.Marshal(api.Error{Error: err.Error()})
	return body
}
