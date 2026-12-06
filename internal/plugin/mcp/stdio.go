package mcp

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log/slog"
	"sync"

	"veylo/internal/base/proc"
)

// stdioTransport speaks newline-delimited JSON-RPC over a child process's
// standard streams. The child runs in its own process tree, so a crash or a
// stop kills whatever it spawned (plan §6.7).
type stdioTransport struct {
	name   string
	proc   *proc.Process
	stdin  io.Writer
	reader *bufio.Reader

	mu     sync.Mutex
	logger *slog.Logger
	closed chan struct{}
	once   sync.Once
}

// newStdio starts a server command and wraps its streams.
func newStdio(ctx context.Context, name, command string, args []string, env map[string]string, dir string, logger *slog.Logger) (*stdioTransport, error) {
	p, err := proc.Start(ctx, proc.Spec{
		Path: command, Args: args, Dir: dir, Env: env,
		KeepStdin: true,
		// MCP servers are long-lived; the caller's context bounds them.
	})
	if err != nil {
		return nil, err
	}
	t := &stdioTransport{
		name: name, proc: p, stdin: p.Stdin(),
		reader: bufio.NewReaderSize(p.Stdout(), 1<<20),
		logger: logger, closed: make(chan struct{}),
	}
	// A server that writes a lot to stderr must not block on a full pipe.
	go func() {
		scan := bufio.NewScanner(p.Stderr())
		scan.Buffer(make([]byte, 0, 4096), 1<<20)
		for scan.Scan() {
			if logger != nil {
				logger.Debug("mcp server stderr", "server", name, "line", scan.Text())
			}
		}
	}()
	go func() {
		_ = p.Wait()
		t.close()
	}()
	return t, nil
}

// Send writes one message.
func (t *stdioTransport) Send(ctx context.Context, msg []byte) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	select {
	case <-t.closed:
		return fmt.Errorf("mcp %s: server exited", t.name)
	default:
	}
	if _, err := t.stdin.Write(append(msg, '\n')); err != nil {
		return fmt.Errorf("mcp %s: write: %w", t.name, err)
	}
	return nil
}

// Recv reads the next message.
func (t *stdioTransport) Recv() ([]byte, error) {
	for {
		line, err := t.reader.ReadBytes('\n')
		if err != nil {
			return nil, err
		}
		// Skip blank lines: some servers separate messages with them.
		if len(trimSpace(line)) == 0 {
			continue
		}
		return line, nil
	}
}

// Close stops the server.
func (t *stdioTransport) Close() error {
	t.close()
	t.proc.Kill()
	return nil
}

// close marks the transport closed once.
func (t *stdioTransport) close() {
	t.once.Do(func() {
		close(t.closed)
		_ = t.proc.CloseStdin()
	})
}

// trimSpace trims ASCII whitespace.
func trimSpace(b []byte) []byte {
	start, end := 0, len(b)
	for start < end && isSpace(b[start]) {
		start++
	}
	for end > start && isSpace(b[end-1]) {
		end--
	}
	return b[start:end]
}

// isSpace reports ASCII whitespace.
func isSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n'
}
