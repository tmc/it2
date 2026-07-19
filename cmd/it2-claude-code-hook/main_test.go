package main

import (
	"encoding/json"
	"testing"
)

func TestEnrich(t *testing.T) {
	const sid = "51CE9FA9"
	const boot = "4D2E08EF"
	const ts = "2026-07-19T00:00:00.000Z"

	t.Run("json object gets _it2 and preserves session_id", func(t *testing.T) {
		payload := []byte(`{"session_id":"455c1c9f","transcript_path":"/x.jsonl"}`)
		line := enrich(payload, sid, boot, ts)

		var obj map[string]json.RawMessage
		if err := json.Unmarshal(line, &obj); err != nil {
			t.Fatalf("output not valid JSON: %v", err)
		}
		if _, ok := obj["session_id"]; !ok {
			t.Error("session_id was dropped")
		}
		var meta map[string]string
		if err := json.Unmarshal(obj["_it2"], &meta); err != nil {
			t.Fatalf("_it2 not an object: %v", err)
		}
		if meta["it2_sid"] != sid || meta["boot_id"] != boot || meta["ts"] != ts {
			t.Errorf("_it2 = %+v, want it2_sid=%s boot_id=%s ts=%s", meta, sid, boot, ts)
		}
	})

	t.Run("empty boot id is omitted", func(t *testing.T) {
		line := enrich([]byte(`{}`), sid, "", ts)
		var obj map[string]json.RawMessage
		json.Unmarshal(line, &obj)
		var meta map[string]string
		json.Unmarshal(obj["_it2"], &meta)
		if _, ok := meta["boot_id"]; ok {
			t.Errorf("boot_id should be omitted when empty, got %q", meta["boot_id"])
		}
	})

	t.Run("non-json payload is wrapped, line stays valid json", func(t *testing.T) {
		line := enrich([]byte("not json at all"), sid, boot, ts)
		var wrapped struct {
			Raw string            `json:"raw"`
			It2 map[string]string `json:"_it2"`
		}
		if err := json.Unmarshal(line, &wrapped); err != nil {
			t.Fatalf("wrapped output not valid JSON: %v", err)
		}
		if wrapped.Raw != "not json at all" {
			t.Errorf("raw = %q, want %q", wrapped.Raw, "not json at all")
		}
		if wrapped.It2["it2_sid"] != sid {
			t.Errorf("_it2.it2_sid = %q, want %q", wrapped.It2["it2_sid"], sid)
		}
	})

	t.Run("json array is wrapped rather than corrupted", func(t *testing.T) {
		line := enrich([]byte(`[1,2,3]`), sid, boot, ts)
		if !json.Valid(line) {
			t.Fatalf("output not valid JSON: %s", line)
		}
		var wrapped struct {
			Raw string `json:"raw"`
		}
		if err := json.Unmarshal(line, &wrapped); err != nil || wrapped.Raw != "[1,2,3]" {
			t.Errorf("array not wrapped as raw: line=%s", line)
		}
	})
}
