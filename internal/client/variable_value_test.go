package client

import "testing"

func TestEncodeVariableValue(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"bare string", "hello", `"hello"`},
		{"bare UUID", "455c1c9f-c12a", `"455c1c9f-c12a"`},
		{"quoted string", `"hello"`, `"hello"`},
		{"object", `{"a":1}`, `{"a":1}`},
		{"array", `[1,2,3]`, `[1,2,3]`},
		{"number", "42", "42"},
		{"bool", "true", "true"},
		{"null", "null", "null"},
		{"empty string", "", `""`},
		{"spaces", "hello world", `"hello world"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := EncodeVariableValue(tt.in)
			if err != nil {
				t.Fatalf("EncodeVariableValue(%q): %v", tt.in, err)
			}
			if got != tt.want {
				t.Errorf("EncodeVariableValue(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestDecodeVariableValue(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"string", `"hello"`, "hello"},
		{"string with spaces", `"hello world"`, "hello world"},
		{"object", `{"a":1}`, `{"a":1}`},
		{"array", `[1,2,3]`, `[1,2,3]`},
		{"number", "42", "42"},
		{"non-JSON", "not json", "not json"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := DecodeVariableValue(tt.in); got != tt.want {
				t.Errorf("DecodeVariableValue(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestVariableValueRoundTrip(t *testing.T) {
	for _, value := range []string{"hello", "455c1c9f-c12a-4d67", "hello world", ""} {
		encoded, err := EncodeVariableValue(value)
		if err != nil {
			t.Fatalf("EncodeVariableValue(%q): %v", value, err)
		}
		if got := DecodeVariableValue(encoded); got != value {
			t.Errorf("round trip %q = %q", value, got)
		}
	}
}
