package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/contextpack"
	"github.com/Y4NN777/7codagents-orch/internal/continuity"
	"github.com/Y4NN777/7codagents-orch/internal/host/claude"
	"github.com/Y4NN777/7codagents-orch/internal/host/codex"
	"github.com/Y4NN777/7codagents-orch/internal/workspace"
)

type restartRecord struct {
	sessionRecord
	Started, Finished time.Time
	Process           int
	WorkspaceDigest   string
	Strategy          string                `json:",omitempty"`
	Recovered         bool                  `json:",omitempty"`
	Staged            bool                  `json:",omitempty"`
	Estimate          *contextpack.Estimate `json:",omitempty"`
}
type dispatchTurn func(*sessionRecord, string, string, []byte) ([]byte, error)

func restart(provider, arg string, out io.Writer) error {
	turn, e := strconv.Atoi(arg)
	if e != nil || os.Getenv("ORCH_EVAL_CONFIRM") != "YES" || (provider != "codex" && provider != "claude-code") {
		return errors.New("explicit restart authorization required")
	}
	root := os.Getenv("ORCH_EVAL_ROOT")
	if provider == "codex" {
		home := os.Getenv("ORCH_CODEX_HOME")
		cfg, e := os.ReadFile(filepath.Join(home, "config.toml"))
		if home == "" || e != nil || string(cfg) != "model = \"gpt-5.6-luna\"\nmodel_reasoning_effort = \"low\"\n" {
			return errors.New("expected pinned model")
		}
	}
	return runRestart(root, provider, turn, out, func(s *sessionRecord, dir, text string, prior []byte) ([]byte, error) {
		if provider == "codex" {
			h := codex.New(codex.Options{StateSource: os.Getenv("ORCH_CODEX_HOME"), StateRoot: os.Getenv("ORCH_CODEX_STATE_ROOT"), RollingResume: true})
			defer h.ForgetRollout()
			if turn > 1 {
				if e := h.LoadRollout(prior); e != nil {
					return nil, e
				}
			}
			if e := s.dispatch(h, dir, text); e != nil {
				return nil, e
			}
			return h.TakeRollout()
		}
		h := claude.New(claude.Options{PermissionMode: "acceptEdits", IsolationPath: os.Getenv("ORCH_ISOLATION")})
		return nil, s.dispatch(h, dir, text)
	})
}

func runRestart(root, provider string, turn int, out io.Writer, dispatch dispatchTurn) error {
	if !filepath.IsAbs(root) || filepath.Clean(root) != root || turn < 1 || turn > 5 {
		return continuity.ErrState
	}
	f := release{work: filepath.Join(root, "work"), reference: filepath.Join(root, "reference"), context: filepath.Join(root, "context")}
	dir := filepath.Join(root, "private")
	if turn == 1 {
		if e := os.Mkdir(root, 0700); e != nil {
			return e
		}
		if e := os.Mkdir(dir, 0700); e != nil {
			return e
		}
		if _, e := newRelease(root); e != nil {
			return e
		}
	}
	model := "claude-haiku-4-5-20251001"
	if provider == "codex" {
		model = "gpt-5.6-luna"
	}
	key := continuity.Key{Provider: provider, Mission: "M", Assignment: "release", Model: model, Workspace: f.work}
	base, e := workspace.ArtifactDigest(f.work)
	if e != nil {
		return e
	}
	ref, e := workspace.ArtifactDigest(f.reference)
	if e != nil || base != ref {
		return continuity.ErrState
	}
	lease, e := continuity.Begin(dir, key, turn-1, base)
	if e != nil {
		return e
	}
	defer lease.Close()
	prev := lease.Previous
	var cp *contextpack.Checkpoint
	mode := "restart-ranked"
	if turn > 1 {
		cp, e = contextpack.Restore(prev.Context, prev.Session)
		if e != nil {
			return e
		}
		mode = "restart-focused"
	}
	format, path := os.Getenv("ORCH_EVAL_FORMAT"), os.Getenv("ORCH_EVAL_LEDGER")
	basis := "reported"
	if provider == "codex" {
		basis = "estimated"
	}
	var history *contextpack.History
	strategy := format
	if format == "" {
		format = "auto"
	} else if format == "auto" {
		history, e = contextpack.ReadHistory(path, "release", basis)
		if e != nil {
			return e
		}
	}
	t, name, want, e := f.render(turn-1, model, cp, prev.Session, prev.Used, mode, format, history)
	if e != nil {
		return e
	}
	if len(t.Sources)+t.Reused != records || f.verify(name, want) == nil {
		return continuity.ErrState
	}
	s := restartRecord{Strategy: strategy, Recovered: lease.Recovered, Estimate: t.Economy, Started: time.Now().UTC(), Process: os.Getpid(), sessionRecord: sessionRecord{trial: trial{Provider: provider, Arm: mode, Status: "failed"}, id: prev.Session, Turn: turn, Sent: len(t.Sources), Reused: t.Reused, PromptTokens: t.Tokens, PromptDigest: t.Digest, Format: t.Format, Remaining: t.TokenLimit}}
	rollout, e := dispatch(&s.sessionRecord, f.work, t.Text, prev.Rollout)
	defer clear(rollout)
	if s.Results == 1 {
		if costErr := s.charge(); e == nil {
			e = costErr
		}
	}
	if e == nil && (s.Results != 1 || s.SessionHash != sum([]byte(s.id))) {
		e = continuity.ErrState
	}
	if e == nil {
		e = f.verify(name, want)
	}
	if e == nil {
		cp, e = t.Confirm(s.id)
	}
	var data []byte
	if e == nil {
		data, e = cp.Encode()
	}
	if e == nil {
		s.WorkspaceDigest, e = workspace.ArtifactDigest(f.work)
	}
	if e == nil {
		e = lease.Stage(continuity.Snapshot{Session: s.id, Artifact: s.WorkspaceDigest, Used: prev.Used + t.Tokens + int(*s.Tokens.Output), Context: data, Rollout: rollout})
	}
	if e == nil {
		s.Status, s.Decision, s.Digest = "passed", "READY", sum([]byte(want))
	}
	if path != "" && s.Results == 1 && s.SessionHash != "" {
		cost := s.ReportedUSD
		if provider == "codex" {
			cost = s.EstimatedUSD
		}
		if cost != nil {
			kind := "focused"
			if turn == 1 {
				kind = "full"
			} else if s.Sent == records {
				kind = "resend"
			}
			obs := contextpack.Observation{ID: s.SessionHash + "-" + strconv.Itoa(turn), Workload: "release", Basis: basis, Model: model, Format: s.Format, Mode: kind, USD: *cost, Verified: e == nil}
			if err := contextpack.Record(path, obs); err != nil {
				return err
			}
		}
	}
	if e == nil {
		s.Staged = os.Getenv("ORCH_EVAL_STOP_AFTER_STAGE") == strconv.Itoa(turn)
		if !s.Staged {
			e = lease.Finish()
		}
	}
	s.Finished = time.Now().UTC()
	if writeErr := json.NewEncoder(out).Encode(s); writeErr != nil {
		return writeErr
	}
	return e
}
