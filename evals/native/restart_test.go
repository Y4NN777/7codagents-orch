package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRestartRelease(t *testing.T) {
	setupRestartKey(t)
	t.Setenv("ORCH_EVAL_FORMAT", "json")
	t.Setenv("ORCH_EVAL_STOP_AFTER_STAGE", "2")
	t.Setenv("ORCH_EVAL_LEDGER", filepath.Join(t.TempDir(), "costs"))

	t.Setenv("ORCH_EVAL_CONFIRM", "")
	if restart("codex", "1", io.Discard) == nil {
		t.Fatal("missing consent")
	}
	root := filepath.Join(t.TempDir(), "trial")
	for i := 1; i <= 5; i++ {
		index := i
		var b bytes.Buffer
		if i == 4 {
			t.Setenv("ORCH_EVAL_FORMAT", "auto")
		}
		e := runRestart(root, "claude-code", i, &b, func(s *sessionRecord, dir, text string, prior []byte) ([]byte, error) {
			if index == 1 && s.Format != "json" {
				t.Fatal("forced JSON ignored", s.Format)
			}
			if !strings.Contains(text, "NEVER write the literal word REGION") {
				t.Fatal("ambiguous key placeholder")
			}
			if index > 1 && s.id != "native" {
				t.Fatal("lost session")
			}
			s.id = "native"
			s.SessionHash = sum([]byte(s.id))
			s.Results = 1
			s.Milliseconds = 1
			s.observeFake()
			f := release{work: dir, context: filepath.Join(root, "context")}
			_, name, want, e := f.compile(index-1, "claude-haiku-4-5-20251001", nil, "", 0, "full")
			if e != nil {
				return nil, e
			}
			return nil, os.WriteFile(filepath.Join(dir, name), []byte(want), 0644)
		})
		if e != nil {
			t.Fatal(i, e)
		}
		var r restartRecord
		if json.Unmarshal(b.Bytes(), &r) != nil || r.Recovered != (i == 3) || r.Staged != (i == 2) || r.Format != "json" || i >= 4 && r.Estimate == nil {
			t.Fatal(i, r)
		}
	}
	if runRestart(root, "claude-code", 5, io.Discard, nil) == nil {
		t.Fatal("replay")
	}
}
func (s *sessionRecord) observeFake() {
	v := int64(5)
	cost := 0.01
	s.Tokens = usage{Input: &v, Output: &v, Read: &v, Created: &v}
	s.ReportedUSD = &cost
}

func setupRestartKey(t *testing.T) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "key")
	if e := os.WriteFile(p, make([]byte, 32), 0600); e != nil {
		t.Fatal(e)
	}
	t.Setenv("ORCH_RESTART_KEY", p)
}
