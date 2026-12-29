package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Y4NN777/7codagents-orch/internal/contextpack"
	"github.com/Y4NN777/7codagents-orch/internal/workspace"
	"io"
	"math"
	"os"
	"path/filepath"
	"time"
)

type restartSummary struct {
	sessionTotals
	IdleSeconds int64
}

func auditRestart(in io.Reader, out io.Writer) error {
	d := json.NewDecoder(in)
	d.DisallowUnknownFields()
	results := map[string]restartSummary{}
	seen := map[string]bool{}
	processes := map[int]bool{}
	for _, key := range []string{"codex-pilot", "claude-interrupted", "codex", "claude-code"} {
		dir, e := os.MkdirTemp("", "restart-audit-")
		if e != nil {
			return e
		}
		defer os.RemoveAll(dir)
		fixture, e := newArchivedRelease(dir)
		if e != nil {
			return e
		}
		// Live runs use umask 077. Match permissions explicitly without changing
		// the caller's process-wide file creation mask.
		e = filepath.WalkDir(fixture.work, func(p string, entry os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !entry.IsDir() {
				return os.Chmod(p, 0600)
			}
			return nil
		})
		if e != nil {
			return e
		}
		provider, model, turns := "codex", "gpt-5.6-luna", 5
		if key == "claude-interrupted" {
			turns = 2
		}
		if key == "claude-code" || key == "claude-interrupted" {
			provider, model = "claude-code", "claude-haiku-4-5-20251001"
		}
		if key == "codex-pilot" {
			turns = 1
		}
		var cp *contextpack.Checkpoint
		var session string
		var previous time.Time
		used := 0
		var v restartSummary
		for i := 0; i < turns; i++ {
			var r restartRecord
			if e = d.Decode(&r); e != nil {
				return e
			}
			if i == 0 {
				session = r.SessionHash
				if seen[session] || !artifactDigest.MatchString(session) {
					return errors.New("invalid session fingerprint")
				}
				seen[session] = true
			}
			if r.Provider != provider || r.Turn != i+1 || r.Process <= 0 || processes[r.Process] || r.SessionHash != session || r.Results != 1 || r.Milliseconds <= 0 || r.Started.IsZero() || !r.Finished.After(r.Started) || r.Started.Before(previous) || r.Finished.Sub(r.Started).Milliseconds() < r.Milliseconds {
				return errors.New("invalid process, session or chronology")
			}
			processes[r.Process] = true
			if i == 2 {
				v.IdleSeconds = int64(r.Started.Sub(previous) / time.Second)
				if v.IdleSeconds < 7200 {
					return errors.New("interruption shorter than two hours")
				}
			}
			previous = r.Finished
			mode := "restart-focused"
			if i == 0 {
				mode = "restart-ranked"
			}
			if key == "codex-pilot" || key == "claude-interrupted" {
				mode = mode[len("restart-"):]
			}
			t, name, want, e := fixture.compile(i, model, cp, session, used, mode)
			if e != nil {
				return e
			}
			if r.Arm != mode || r.PromptDigest != t.Digest || r.Format != t.Format || r.Sent != len(t.Sources) || r.Reused != t.Reused || r.PromptTokens != t.Tokens || r.Remaining != t.TokenLimit {
				return fmt.Errorf("prompt drift at %s turn %d", key, r.Turn)
			}
			observed := r.EstimatedUSD
			if e = r.charge(); e != nil {
				return e
			}
			if provider == "codex" {
				if observed == nil || r.ReportedUSD != nil || math.Abs(*observed-*r.EstimatedUSD) > 1e-10 {
					return errors.New("invalid estimate")
				}
				v.SumReportedOrEstimatedUSD += *observed
			} else {
				v.SumReportedOrEstimatedUSD += *r.ReportedUSD
			}
			v.Turns++
			v.PromptTokens += t.Tokens
			v.Sent += r.Sent
			v.Reused += r.Reused
			v.Milliseconds += r.Milliseconds
			if key == "codex-pilot" {
				if r.Status != "failed" || r.Digest != "" || r.Decision != "" || r.WorkspaceDigest != "" {
					return errors.New("missing failed pilot")
				}
				v.Failures++
				continue
			}
			if e = os.WriteFile(filepath.Join(fixture.work, name), []byte(want), 0600); e != nil {
				return e
			}
			digest, e := workspace.ArtifactDigest(fixture.work)
			if e != nil || r.WorkspaceDigest != digest || r.Digest != sum([]byte(want)) || r.Status != "passed" || r.Decision != "READY" {
				return fmt.Errorf("unverified workspace at %s turn %d", key, r.Turn)
			}
			cp, e = t.Confirm(session)
			if e != nil {
				return e
			}
			used += t.Tokens + int(*r.Tokens.Output)
		}
		results[key] = v
	}
	if d.Decode(new(restartRecord)) != io.EOF {
		return errors.New("unexpected trailing records")
	}
	return json.NewEncoder(out).Encode(results)
}
