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
