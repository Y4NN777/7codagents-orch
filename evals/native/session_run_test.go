package main

import (
	"github.com/Y4NN777/7codagents-orch/internal/host"
	"io"
	"testing"
)

func TestSessionGate(t *testing.T) {
	t.Setenv("ORCH_EVAL_CONFIRM", "")
	if runSession("codex", "full", io.Discard) == nil {
		t.Fatal("missing consent")
	}
	v := sessionRecord{}
	if v.event(host.Event{Type: "session.started", Payload: map[string]any{"session_id": "a"}}) != nil {
		t.Fatal("first")
	}
	if v.event(host.Event{Type: "run.terminated", Payload: map[string]any{"session_id": "b"}}) == nil {
		t.Fatal("drift")
	}
}

func TestSessionCounters(t *testing.T) {
	s := sessionRecord{trial: trial{Provider: "codex"}}
	s.observe(map[string]any{"usage": map[string]int64{"input_tokens": 310000, "cached_input_tokens": 290000, "output_tokens": 2000}})
	if e := s.charge(); e != nil || s.EstimatedUSD == nil || *s.EstimatedUSD < 0.01219 || *s.EstimatedUSD > 0.01221 {
		t.Fatal(e)
	}
	*s.Tokens.Cached = 310001
	if s.charge() == nil {
		t.Fatal("invalid usage")
	}
}
