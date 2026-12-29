package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"testing"
)

func TestLongAudit(t *testing.T) {
	b, err := os.ReadFile("../results/long.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if err := auditLong(bytes.NewReader(b), io.Discard); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*trial){
		"revision":  func(r *trial) { r.Revision = "0123456789012345678901234567890123456789" },
		"notes":     func(r *trial) { r.Long.Sources-- },
		"artifact":  func(r *trial) { r.Digest = r.Long.Digest },
		"handoff":   func(r *trial) { r.Long.Linked = false },
		"charge":    func(r *trial) { *r.EstimatedUSD += 0.001 },
		"usage":     func(r *trial) { r.Tokens.Cached = nil },
		"canonical": func(r *trial) { r.Long.Canonical = r.Digest },
		"auto":      func(r *trial) { r.Long.Bytes++ },
	} {
		lines := bytes.Split(b, []byte("\n"))
		var r trial
		if err := json.Unmarshal(lines[12], &r); err != nil {
			t.Fatal(err)
		}
		change(&r)
		lines[12], err = json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		if auditLong(bytes.NewReader(bytes.Join(lines, []byte("\n"))), io.Discard) == nil {
			t.Error(name)
		}
	}
}
