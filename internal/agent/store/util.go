package store

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
)

// hashBytes returns the lowercase hex sha256 of data.
func hashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// readerOf returns a reader over a copy of data.
func readerOf(data []byte) io.Reader {
	return bytes.NewReader(data)
}
