// Package id generates opaque identifiers shared by every module.
//
// An ID is 16 random bytes encoded as 26 lowercase base32 characters, so it
// stores as plain text in SQLite and JSON, sorts arbitrarily, and never leaks
// the kind of the row it names. Types that need their own identity alias
// id.ID (for example contract.ThreadID) instead of defining a new string type.
package id

import (
	"crypto/rand"
	"encoding/base32"
	"errors"
	"fmt"
	"strings"
)

// ID is an opaque identifier. The zero value is the empty ID.
type ID string

// encoding is RFC 4648 base32 with the lowercase alphabet and no padding:
// 16 input bytes always produce exactly 26 characters.
func encoding() *base32.Encoding {
	return base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)
}

// decodedLen is the byte length of the value behind a well-formed ID.
const decodedLen = 16

// New returns a random ID. It panics only if the operating system cannot
// produce random bytes at all, in which case the process has no business
// running.
func New() ID {
	var b [decodedLen]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(fmt.Errorf("kit/id: read randomness: %w", err))
	}
	return ID(strings.ToLower(encoding().EncodeToString(b[:])))
}

// Parse validates s as an ID produced by New.
func Parse(s string) (ID, error) {
	if len(s) != 26 {
		return "", fmt.Errorf("kit/id: %q is not an ID: want 26 characters, have %d", s, len(s))
	}
	if s != strings.ToLower(s) {
		return "", fmt.Errorf("kit/id: %q is not an ID: not lowercase", s)
	}
	b, err := encoding().DecodeString(s)
	if err != nil {
		return "", fmt.Errorf("kit/id: %q is not an ID: %w", s, err)
	}
	if len(b) != decodedLen {
		return "", fmt.Errorf("kit/id: %q is not an ID: %d bytes", s, len(b))
	}
	return ID(s), nil
}

// IsZero reports whether i is the empty ID.
func (i ID) IsZero() bool { return i == "" }

// String returns the text form of i.
func (i ID) String() string { return string(i) }

// ErrEmpty is returned by Parse when the input is empty.
var ErrEmpty = errors.New("kit/id: empty ID")

// MustParse is Parse for IDs baked into code, such as fixture data.
func MustParse(s string) ID {
	i, err := Parse(s)
	if err != nil {
		panic(err)
	}
	return i
}
