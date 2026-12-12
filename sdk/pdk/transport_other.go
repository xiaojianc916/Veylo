//go:build !wasip1

package pdk

import "errors"

var ErrNotWASM = errors.New("pdk: host functions are only available in a wasip1 plugin")

func hostCall(name string, in []byte) ([]byte, error) { return nil, ErrNotWASM }
