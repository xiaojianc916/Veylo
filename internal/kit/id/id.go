package id

import (
	"crypto/rand"
	"encoding/base32"
	"errors"
	"fmt"
	"strings"
)

type ID string

func encoding() *base32.Encoding {
	return base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)
}

const decodedLen = 16

func New() ID {
	var b [decodedLen]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(fmt.Errorf("kit/id: read randomness: %w", err))
	}
	return ID(strings.ToLower(encoding().EncodeToString(b[:])))
}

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

func (i ID) IsZero() bool { return i == "" }

func (i ID) String() string { return string(i) }

var ErrEmpty = errors.New("kit/id: empty ID")

func MustParse(s string) ID {
	i, err := Parse(s)
	if err != nil {
		panic(err)
	}
	return i
}
