package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"

	"github.com/Y4NN777/7codagents-orch/internal/contextpack"
)

type sessionTotals struct {
	Failures, Turns, PromptTokens, Sent, Reused int
	Milliseconds                                int64
	SumReportedOrEstimatedUSD                   float64
}

func auditSessions(in io.Reader, out io.Writer) error {
	dir, e := os.MkdirTemp("", "session-audit-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(dir)
	fixture, e := newArchivedRelease(dir)
	if e != nil {
		return e
	}
	d := json.NewDecoder(in)
	d.DisallowUnknownFields()
	result := map[string]sessionTotals{}
	seen := map[string]bool{}
	// Preserve stopped pilots alongside complete series, including their costs.
	for _, series := range []struct {
		provider, mode, model, label string
		stop                         int
	}{
		{"claude-code", "full", "claude-haiku-4-5-20251001", "full", 0},
		{"claude-code", "delta", "claude-haiku-4-5-20251001", "delta", 0},
		{"claude-code", "focused", "claude-haiku-4-5-20251001", "focused", 0},
		{"codex", "focused", "gpt-5.6-luna", "focused", 0},
		{"codex", "full", "gpt-5.6-luna", "full", 0},
		{"codex", "delta", "gpt-5.6-luna", "pilot-delta", 2},
		{"codex", "full", "gpt-5.6-luna", "pilot-full", 2},
		{"codex", "delta", "gpt-5.6-luna", "delta-attempt-1", 1},
		{"codex", "delta", "gpt-5.6-luna", "delta-attempt-2", 1},
		{"codex", "delta", "gpt-5.6-luna", "delta-diagnostic", 1},
		{"codex", "ranked", "gpt-5.6-luna", "ranked", 0},
	} {
		var cp *contextpack.Checkpoint
		var id string
		var v sessionTotals
		used := 0
		for i := 0; i < 5; i++ {
			var s sessionRecord
			if e = d.Decode(&s); e != nil {
				return e
			}
			if i == 0 {
				id = s.SessionHash
				if seen[id] || !artifactDigest.MatchString(id) {
					return errors.New("invalid or repeated session")
				}
				seen[id] = true
			}
			if s.Provider != series.provider || s.Arm != series.mode || s.SessionHash != id || s.Turn != i+1 || s.Results != 1 || s.Milliseconds <= 0 || s.Long != nil || s.Chain != nil {
				return errors.New("session discontinuity")
			}
			t, _, want, e := fixture.compile(i, series.model, cp, id, used, series.mode)
			if e != nil {
				return e
			}
			failed := series.stop == i+1
			if failed {
				if s.Status != "failed" || s.Decision != "" || s.Digest != "" {
					return errors.New("missing failed observation")
				}
				v.Failures++
			} else if s.Status != "passed" || s.Decision != "READY" || s.Digest != sum([]byte(want)) {
				return errors.New("invalid verified turn")
			}
			if s.PromptDigest != t.Digest || s.PromptTokens != t.Tokens || s.Remaining != t.TokenLimit || s.Format != t.Format || s.Reused != t.Reused || s.Sent != len(t.Sources) || s.Reused+s.Sent != records {
				return fmt.Errorf("turn %d does not match reconstructed inputs and output", s.Turn)
			}
			reported := s.EstimatedUSD
			if e = s.charge(); e != nil {
				return e
			}
			if s.Provider == "codex" {
				if reported == nil || s.ReportedUSD != nil || math.Abs(*reported-*s.EstimatedUSD) > 1e-10 {
					return errors.New("session estimate mismatch")
				}
				v.SumReportedOrEstimatedUSD += *s.EstimatedUSD
			} else {
				v.SumReportedOrEstimatedUSD += *s.ReportedUSD
			}
			if !failed && series.mode != "full" {
				cp, e = t.Confirm(id)
				if e != nil {
					return e
				}
			}
			used += t.Tokens + int(*s.Tokens.Output)
			v.Turns++
			v.PromptTokens += t.Tokens
			v.Reused += t.Reused
			v.Sent += s.Sent
			v.Milliseconds += s.Milliseconds
			if failed {
				break
			}
		}
		result[series.provider+"/"+series.label] = v
	}
	if d.Decode(new(sessionRecord)) != io.EOF {
		return errors.New("unexpected additional session records")
	}
	return json.NewEncoder(out).Encode(result)
}
