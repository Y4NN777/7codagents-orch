package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"testing"
)

func TestSessionAudit(t *testing.T) {
	data, e := os.ReadFile("../results/sessions.jsonl")
	if e != nil {
		t.Fatal(e)
	}
	if e = auditSessions(bytes.NewReader(data), io.Discard); e != nil {
		t.Fatal(e)
	}
	for label, edit := range map[string]func(*sessionRecord){
		"new session":     func(s *sessionRecord) { s.SessionHash = s.Digest },
		"usage":           func(s *sessionRecord) { s.PromptTokens++ },
		"artifact":        func(s *sessionRecord) { s.Digest = s.SessionHash },
		"missing sources": func(s *sessionRecord) { s.Reused-- },
		"status":          func(s *sessionRecord) { s.Status = "failed" },
		"prompt":          func(s *sessionRecord) { s.PromptDigest = s.Digest },
		"budget":          func(s *sessionRecord) { s.Remaining++ },
	} {
		lines := bytes.Split(data, []byte("\n"))
		var r sessionRecord
		if e = json.Unmarshal(lines[1], &r); e != nil {
			t.Fatal(e)
		}
		edit(&r)
		lines[1], e = json.Marshal(r)
		if e != nil {
			t.Fatal(e)
		}
		if auditSessions(bytes.NewReader(bytes.Join(lines, []byte("\n"))), io.Discard) == nil {
			t.Fatal(label)
		}
	}
}
