// Package jsonx wraps encoding/json with the conventions the app relies on:
// numbers keep their exact text, unknown fields are reported loudly in
// development, and callers can decode into a value in one call.
package jsonx

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// Marshal encodes v without HTML escaping so that URLs and diff text stay
// readable in the database and in exported files.
func Marshal(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// Raw encodes v, returning it as a raw JSON message. It panics when v cannot
// be encoded, which only happens for types the caller controls.
func Raw(v any) json.RawMessage {
	b, err := Marshal(v)
	if err != nil {
		panic(fmt.Errorf("jsonx: encode %T: %w", v, err))
	}
	return b
}

// Decode decodes raw into T.
func Decode[T any](raw []byte) (T, error) {
	var v T
	if len(raw) == 0 {
		return v, nil
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return v, fmt.Errorf("jsonx: decode %T: %w", v, err)
	}
	return v, nil
}

// UnmarshalStrict decodes data into v and fails on unknown fields.
func UnmarshalStrict(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("jsonx: decode %T: %w", v, err)
	}
	return nil
}

// DecodeStrict decodes raw into T and fails on unknown fields. Use it for
// data written by other programs, such as plugin manifests.
func DecodeStrict[T any](raw []byte) (T, error) {
	var v T
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		return v, fmt.Errorf("jsonx: decode %T: %w", v, err)
	}
	return v, nil
}
