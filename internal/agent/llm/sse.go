package llm

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/base32"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"poietica/internal/agent/core"
)

// SSEReader reads server-sent events.
type SSEReader struct{ r *bufio.Reader }

// NewSSEReader wraps r.
func NewSSEReader(r io.Reader) *SSEReader { return &SSEReader{r: bufio.NewReader(r)} }

// Next returns the next event's name and data. Both are empty at a blank line
// between events? No: it returns only events with data. io.EOF ends the
// stream.
func (s *SSEReader) Next() (event string, data []byte, err error) {
	var dataBuf bytes.Buffer
	for {
		line, err := s.r.ReadString('\n')
		if err != nil && len(line) == 0 {
			if dataBuf.Len() > 0 {
				return event, bytes.TrimSpace(dataBuf.Bytes()), nil
			}
			return "", nil, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if dataBuf.Len() > 0 {
				return event, bytes.TrimSpace(dataBuf.Bytes()), nil
			}
			if err != nil {
				return "", nil, err
			}
			continue
		}
		switch {
		case strings.HasPrefix(line, "event:"):
			event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			if dataBuf.Len() > 0 {
				dataBuf.WriteByte('\n')
			}
			dataBuf.WriteString(strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
		if err != nil {
			return event, bytes.TrimSpace(dataBuf.Bytes()), nil
		}
	}
}

// ProviderID maps an internal call ID to a deterministic provider-safe id.
// Providers see ids only within one request; the mapping needs no storage.
func ProviderID(id core.CallID) string {
	sum := sha256.Sum256([]byte(id))
	enc := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(sum[:])
	return "call_" + strings.ToLower(enc[:22])
}

// TextOf concatenates a message's text parts.
func TextOf(m core.Message) string {
	var b strings.Builder
	for _, p := range m.Parts {
		if p.Kind == core.PartText {
			b.WriteString(p.Text)
		}
	}
	return b.String()
}

// CompatibleOpaque reports whether an opaque part may be sent to a model.
// Default rule: same family and same model. Adapters may loosen it.
func CompatibleOpaque(o *core.Opaque, family Family, model string) bool {
	if o == nil || o.Family != family {
		return false
	}
	if o.Model == "" {
		return true
	}
	return o.Model == model
}

// DecodeArgs decodes a call's arguments for providers that need an object.
func DecodeArgs(raw []byte) (any, error) {
	if len(raw) == 0 {
		return map[string]any{}, nil
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, fmt.Errorf("llm: arguments: %w", err)
	}
	return v, nil
}
