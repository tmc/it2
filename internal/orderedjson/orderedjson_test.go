package orderedjson

import (
	"encoding/json"
	"testing"
)

func TestRoundTripPreservesOrder(t *testing.T) {
	tests := []struct {
		name string
		in   string
	}{
		{"scalar keys", `{"z":1,"a":"two","m":true,"n":null}`},
		{"nested object", `{"outer":{"z":1,"a":2},"first":"x"}`},
		{"array of objects", `{"hooks":[{"matcher":"Bash","hooks":[{"type":"command"}]}]}`},
		{"large integer", `{"timeout":1000000}`},
		{"empty", `{}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var obj Object
			if err := json.Unmarshal([]byte(tt.in), &obj); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			out, err := json.Marshal(&obj)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			if string(out) != tt.in {
				t.Errorf("round trip = %s, want %s", out, tt.in)
			}
		})
	}
}

func TestSetKeepsExistingPosition(t *testing.T) {
	var obj Object
	if err := json.Unmarshal([]byte(`{"a":1,"b":2,"c":3}`), &obj); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	obj.Set("b", json.Number("9"))
	obj.Set("d", json.Number("4"))

	out, err := json.Marshal(&obj)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	want := `{"a":1,"b":9,"c":3,"d":4}`
	if string(out) != want {
		t.Errorf("marshal = %s, want %s", out, want)
	}
}

func TestDelete(t *testing.T) {
	var obj Object
	if err := json.Unmarshal([]byte(`{"a":1,"b":2,"c":3}`), &obj); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	obj.Delete("b")
	obj.Delete("missing")

	out, err := json.Marshal(&obj)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if want := `{"a":1,"c":3}`; string(out) != want {
		t.Errorf("marshal = %s, want %s", out, want)
	}
	if got := obj.Len(); got != 2 {
		t.Errorf("Len = %d, want 2", got)
	}
}

func TestObjectAndArrayAccessors(t *testing.T) {
	var obj Object
	if err := json.Unmarshal([]byte(`{"hooks":{"Stop":[1,2]},"name":"x"}`), &obj); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	hooks, ok := obj.Object("hooks")
	if !ok {
		t.Fatal("Object(hooks) not found")
	}
	if _, ok := hooks.Array("Stop"); !ok {
		t.Error("Array(Stop) not found")
	}
	if _, ok := obj.Object("name"); ok {
		t.Error("Object(name) should not report a string as an object")
	}
	if _, ok := obj.Object("absent"); ok {
		t.Error("Object(absent) should not be found")
	}
}

func TestUnmarshalRejectsNonObject(t *testing.T) {
	var obj Object
	if err := json.Unmarshal([]byte(`[1,2]`), &obj); err == nil {
		t.Fatal("expected an error unmarshaling an array into Object")
	}
}

func TestIndent(t *testing.T) {
	var obj Object
	if err := json.Unmarshal([]byte(`{"b":1,"a":2}`), &obj); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	out, err := obj.Indent("", "  ")
	if err != nil {
		t.Fatalf("indent: %v", err)
	}
	want := "{\n  \"b\": 1,\n  \"a\": 2\n}"
	if string(out) != want {
		t.Errorf("Indent = %q, want %q", out, want)
	}
}
