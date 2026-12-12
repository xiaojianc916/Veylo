package jsonx

import (
	"bytes"
	"encoding/json"
	"fmt"
)

func Marshal(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

func Raw(v any) json.RawMessage {
	b, err := Marshal(v)
	if err != nil {
		panic(fmt.Errorf("jsonx: encode %T: %w", v, err))
	}
	return b
}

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

func UnmarshalStrict(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("jsonx: decode %T: %w", v, err)
	}
	return nil
}

func DecodeStrict[T any](raw []byte) (T, error) {
	var v T
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		return v, fmt.Errorf("jsonx: decode %T: %w", v, err)
	}
	return v, nil
}
