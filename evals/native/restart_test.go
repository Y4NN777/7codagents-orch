package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRestartRelease(t *testing.T) {
	t.Setenv("ORCH_EVAL_CONFIRM", "")
	if restart("codex", "1", io.Discard) == nil {
		t.Fatal("missing consent")
	}
	root := filepath.Join(t.TempDir(), "trial")
	for i := 1; i <= 5; i++ {
		index := i
		e := runRestart(root, "claude-code", i, io.Discard, func(s *sessionRecord, dir, text string, prior []byte) ([]byte, error) {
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
