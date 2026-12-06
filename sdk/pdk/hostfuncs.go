package pdk

import (
	"encoding/json"
	"fmt"

	"veylo/sdk/api"
)

// hostCall is the transport. transport_wasip1.go implements it over the ABI's
// imports; transport_other.go stubs it so the package and its tests build off
// wasm.

func call[T any](name string, req any) (T, error) {
	var zero T
	body, err := json.Marshal(req)
	if err != nil {
		return zero, fmt.Errorf("%s: %w", name, err)
	}
	out, err := hostCall(name, body)
	if err != nil {
		return zero, err
	}
	if err := json.Unmarshal(out, &zero); err != nil {
		return zero, fmt.Errorf("%s: decode result: %w", name, err)
	}
	return zero, nil
}

// Log writes a line to the host log with the plugin's ID attached.
func Log(level, message string) {
	_, _ = call[struct{}](api.HostLog, api.LogRequest{Level: level, Message: message})
}

func KVGet(key string) (string, bool, error) {
	res, err := call[api.KVGetResult](api.HostKVGet, api.KVGetRequest{Key: key})
	return res.Value, res.Found, err
}

func KVSet(key, value string) error {
	_, err := call[struct{}](api.HostKVSet, api.KVSetRequest{Key: key, Value: value})
	return err
}

func KVDelete(key string) error {
	_, err := call[struct{}](api.HostKVDelete, api.KVDeleteRequest{Key: key})
	return err
}

func KVList(prefix string) ([]string, error) {
	res, err := call[api.KVListResult](api.HostKVList, api.KVListRequest{Prefix: prefix})
	return res.Keys, err
}

func SecretGet(key string) (string, bool, error) {
	res, err := call[api.SecretResult](api.HostSecretGet, api.SecretRequest{Key: key})
	return res.Value, res.Found, err
}

// ReadFile reads a file the plugin may see. trunc reports a file cut at the
// host's cap.
func ReadFile(path string) (data []byte, trunc bool, err error) {
	res, err := call[api.FSReadResult](api.HostFSRead, api.FSReadRequest{Path: path})
	return res.Data, res.Truncated, err
}

// WriteFile writes a file inside the allowed roots.
func WriteFile(path string, data []byte, create bool) error {
	_, err := call[struct{}](api.HostFSWrite, api.FSWriteRequest{Path: path, Data: data, Create: create})
	return err
}

// HTTPFetch performs a request to one of the manifest's hosts.
func HTTPFetch(req api.HTTPRequest) (*api.HTTPResponse, error) {
	res, err := call[api.HTTPResponse](api.HostHTTPFetch, req)
	return &res, err
}

func Sessions(limit int) ([]api.SessionSummary, error) {
	res, err := call[api.SessionsListResult](api.HostSessionsList, api.SessionsListRequest{Limit: limit})
	return res.Sessions, err
}

func Session(id string) (*api.SessionGetResult, error) {
	res, err := call[api.SessionGetResult](api.HostSessionsGet, api.SessionGetRequest{ID: id})
	return &res, err
}

// Send starts a session or continues one, returning its ID.
func Send(req api.SessionSendRequest) (string, error) {
	res, err := call[api.SessionSendResult](api.HostSessionsSend, req)
	return res.ID, err
}

func Notify(title, body string) error {
	_, err := call[struct{}](api.HostNotify, api.NotifyRequest{Title: title, Body: body})
	return err
}

func InvalidatePanel(panel string) error {
	_, err := call[struct{}](api.HostPanelInvalidate, api.PanelInvalidateRequest{Panel: panel})
	return err
}

func Emit(name string, payload any) error {
	var raw json.RawMessage
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		raw = data
	}
	_, err := call[struct{}](api.HostEmit, api.EmitRequest{Name: name, Payload: raw})
	return err
}
