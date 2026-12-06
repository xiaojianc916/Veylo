package store

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
)

func hashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func readerOf(data []byte) io.Reader {
	return bytes.NewReader(data)
}
