package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Y4NN777/7codagents-orch/internal/contextpack"
	"github.com/Y4NN777/7codagents-orch/internal/host"
	"github.com/Y4NN777/7codagents-orch/internal/host/claude"
	"github.com/Y4NN777/7codagents-orch/internal/host/codex"
	"io"
	"os"
	"path/filepath"
	"time"
)

type sessionRecord struct {
	trial
	Turn, Reused, Sent, PromptTokens, Remaining int
	Format, PromptDigest, SessionHash           string
	id                                          string
	terminal                                    bool
}

func (s *sessionRecord) event(e host.Event) error {
	if id, _ := e.Payload["session_id"].(string); id != "" {
		if s.id != "" && id != s.id {
			return errors.New("session drift")
		}
		s.id = id
		if e.Type == "session.started" || e.Type == host.EventRunTerminated {
			s.SessionHash = sum([]byte(id))
		}
	}
	if e.Type == "run.result" {
		s.observe(e.Payload)
	}
	if e.Type == host.EventRunTerminated {
		s.terminal = e.Payload["result"] == "success" && e.Payload["outcome"] == "exited" && e.Payload["events_dropped"] == nil && e.Payload["spool_failed"] == nil
	}
	return nil
}
func (s *sessionRecord) dispatch(h host.Host, dir, text string) error {
	start := time.Now()
	defer func() { s.Milliseconds = time.Since(start).Milliseconds() }()
	id := fmt.Sprintf("release-%d", s.Turn)
	var handle host.RunHandle
	var stream <-chan host.Event
	var err error
	if s.Turn == 1 {
		handle, stream, err = h.Start(host.LaunchSpec{RunID: id, Attempt: 1, MissionID: "M", AssignmentID: "release", Workspace: dir, Prompt: text, Deadline: start.Add(limit)})
	} else {
		handle, stream, err = h.Resume(host.ResumeSpec{RunID: id, Attempt: s.Turn, MissionID: "M", AssignmentID: "release", Workspace: dir, Prompt: text, NativeSessionID: s.id, Deadline: start.Add(limit)})
	}
	if err != nil {
		return fmt.Errorf("host start: %w", err)
	}
	for e := range stream {
		if issue := s.event(e); issue != nil {
			err = issue
		}
	}
	if e := h.Stop(handle); e != nil {
		return e
	}
	if err != nil {
		return err
	}
	if s.SessionHash == "" || !s.terminal || s.Results != 1 {
		return errors.New("unconfirmed native turn")
	}
	return nil
}
func runSession(provider, arm string, out io.Writer) error {
	if os.Getenv("ORCH_EVAL_CONFIRM") != "YES" || (arm != "full" && arm != "focused" && arm != "delta" && arm != "ranked") || (provider != "codex" && provider != "claude-code") {
		return errors.New("confirmation, provider and session mode required")
	}
	root, e := trialRoot()
	if e != nil {
		return e
	}
	defer os.RemoveAll(root)
	f, e := newRelease(root)
	if e != nil {
		return e
	}
	var h host.Host
	model := "claude-haiku-4-5-20251001"
	if provider == "codex" {
		model = "gpt-5.6-luna"
		home := os.Getenv("ORCH_CODEX_HOME")
		cfg, e := os.ReadFile(filepath.Join(home, "config.toml"))
		if home == "" || e != nil || string(cfg) != "model = \"gpt-5.6-luna\"\nmodel_reasoning_effort = \"low\"\n" {
			return errors.New("expected pinned model")
		}
		ch := codex.New(codex.Options{StateSource: home, StateRoot: os.Getenv("ORCH_CODEX_STATE_ROOT"), RollingResume: true})
		defer ch.ForgetRollout()
		h = ch
	} else {
		h = claude.New(claude.Options{PermissionMode: "acceptEdits", IsolationPath: os.Getenv("ORCH_ISOLATION")})
	}
	if h.Probe().Resume == host.Unsupported {
		return errors.New("resume unavailable")
	}
	var cp *contextpack.Checkpoint
	var session string
	used := 0
	for i := 0; i < 5; i++ {
		t, name, want, e := f.compile(i, model, cp, session, used, arm)
		if e != nil {
			return e
		}
		if len(t.Sources)+t.Reused != records || len(t.Inputs) < 4 || f.verify(name, want) == nil {
			return errors.New("bad preflight")
		}
		s := sessionRecord{trial: trial{Provider: provider, Arm: arm, Status: "failed"}, id: session, Turn: i + 1, Sent: len(t.Sources), Reused: t.Reused, PromptTokens: t.Tokens, PromptDigest: t.Digest, Format: t.Format, Remaining: t.TokenLimit}
		e = s.dispatch(h, f.work, t.Text)
		if e == nil {
			e = f.verify(name, want)
		}
		if e == nil {
			e = s.charge()
		}
		if e == nil {
			session = s.id
			if arm != "full" {
				cp, e = t.Confirm(session)
			}
		}
		if e == nil {
			s.Status, s.Decision, s.Digest = "passed", "READY", sum([]byte(want))
			used += t.Tokens + int(*s.Tokens.Output)
		}
		if err := json.NewEncoder(out).Encode(s); err != nil {
			return err
		}
		if e != nil {
			return fmt.Errorf("turn %d: %w", i+1, e)
		}
	}
	return nil
}

// Resumed CLI counters may aggregate many tool calls and earlier turns.
// Record a standard-rate proxy on each reported total. This is independent
// of the single-request size guard used by the standalone benchmark.
func (s *sessionRecord) charge() error {
	if s.Provider == "claude-code" {
		return (&totals{}).addLong(s.trial)
	}
	u := s.Tokens
	if u.Input == nil || u.Cached == nil || u.Output == nil || *u.Cached < 0 || *u.Input < *u.Cached || *u.Output <= 0 {
		return errors.New("invalid session counters")
	}
	usd := (float64(*u.Input-*u.Cached)*0.20 + float64(*u.Cached)*0.02 + float64(*u.Output)*1.20) / 1e6
	s.EstimatedUSD = &usd
	if usd > 0.75 {
		return errors.New("session turn exceeds target")
	}
	return nil
}
