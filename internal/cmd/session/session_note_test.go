package session

import "testing"

func TestSessionNoteJSON(t *testing.T) {
	for _, tt := range []struct {
		value string
		ok    bool
	}{
		{`{"text":""}`, true}, {`{"visible":false}`, true},
		{`{"text":"-quoted\"","collapsed":true}`, true},
		{`{}`, false}, {`null`, false}, {`[]`, false}, {`"text"`, false}, {`{bad}`, false},
	} {
		t.Run(tt.value, func(t *testing.T) {
			got, err := formatValueAsJSON("session_note", tt.value)
			if (err == nil) != tt.ok || (tt.ok && got != tt.value) {
				t.Fatalf("got %q, err %v", got, err)
			}
		})
	}
}
