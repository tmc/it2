package client

import (
	"encoding/json"
	"fmt"
)

// EncodeVariableValue returns value in the JSON-encoded form required by the
// iTerm2 variable API. Valid JSON passes through unchanged; other values are
// encoded as JSON strings.
func EncodeVariableValue(value string) (string, error) {
	var v any
	if json.Unmarshal([]byte(value), &v) == nil {
		return value, nil
	}
	b, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("encode variable value: %w", err)
	}
	return string(b), nil
}

// DecodeVariableValue removes the JSON quoting from a string value. Other JSON
// values and non-JSON input are returned unchanged.
func DecodeVariableValue(value string) string {
	var s string
	if json.Unmarshal([]byte(value), &s) == nil {
		return s
	}
	return value
}
