package domain

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"
)

// NewID returns a sortable identifier with a short type prefix, such as
// "th_m4x2k9v0a1b2c3d4". It is not a UUID: local IDs only need to be unique
// on this machine and roughly ordered by creation time.
func NewID(prefix string) string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand does not fail in practice; keep IDs unique if it does.
		return fmt.Sprintf("%s_%d", prefix, time.Now().UnixNano())
	}
	return fmt.Sprintf("%s_%x%s", prefix, time.Now().UnixMilli(), hex.EncodeToString(b[:]))
}

// Now returns the current time truncated to milliseconds, which is the
// precision the store keeps.
func Now() time.Time { return time.Now().Truncate(time.Millisecond) }
