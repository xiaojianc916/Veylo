//go:build !wasip1

package pdk

import "errors"

// ErrNotWASM is what host builds return for a host call. The package still
// builds and its tests run on the developer's platform; only the wasm transport
// is missing.
var ErrNotWASM = errors.New("pdk: host functions are only available in a wasip1 plugin")

// hostCall is the non-wasm stub.
func hostCall(name string, in []byte) ([]byte, error) { return nil, ErrNotWASM }
