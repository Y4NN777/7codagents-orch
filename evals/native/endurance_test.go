package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/contextpack"
	"github.com/Y4NN777/7codagents-orch/internal/workspace"
)

// Replay the actual inputs, costs and independent workspace expectations
// without invoking a provider or requiring a native profile.
func TestEnduranceEvidence(t *testing.T) {
	f, e := os.Open("../results/endurance.jsonl")
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields()
	sessions := map[string]bool{}
	processes := map[int]bool{}
	for _, provider := range []string{"claude-code", "codex"} {
		model, basis := "claude-haiku-4-5-20251001", "reported"
		order := []string{"markdown", "json", "toon", "auto"}
		if provider == "codex" {
			model, basis = "gpt-5.6-luna", "estimated"
			order[0], order[2] = order[2], order[0]
		}
		history := contextpack.History{Workload: "release", Basis: basis}
		var training contextpack.History
		var held []restartRecord
		var last time.Time
		var spent float64
		for _, format := range order {
			fx, e := newArchivedRelease(t.TempDir())
			if e != nil {
				t.Fatal(e)
			}
			if e = filepath.WalkDir(fx.work, func(p string, d os.DirEntry, e error) error {
				if e != nil || d.IsDir() {
					return e
				}
				return os.Chmod(p, 0600)
			}); e != nil {
				t.Fatal(e)
			}
			var cp *contextpack.Checkpoint
			var session string
			used, n := 0, 3
			var h *contextpack.History
			if format == "auto" {
				n = 5
				h = &history
			}
			for i := 1; i <= n; i++ {
				var r restartRecord
				if e = dec.Decode(&r); e != nil {
					t.Fatal(provider, format, i, e)
				}
				if i == 1 {
					session = r.SessionHash
					if sessions[session] || !artifactDigest.MatchString(session) {
						t.Fatal("session reused")
					}
					sessions[session] = true
				}
				if r.Provider != provider || r.Strategy != format || r.Turn != i || r.Results != 1 || r.SessionHash != session || r.Process <= 0 || processes[r.Process] || r.Started.IsZero() || r.Started.Before(last) || r.Milliseconds <= 0 || r.Finished.Sub(r.Started).Milliseconds() < r.Milliseconds {
					t.Fatal("identity or time", provider, format, i)
				}
				processes[r.Process] = true
				if r.Staged != (h != nil && i == 2) || r.Recovered != (h != nil && i == 3) || r.Recovered && r.Started.Sub(last) < 8*time.Hour {
					t.Fatal("recovery", provider, i)
				}
				last = r.Finished
				mode, kind := "restart-focused", "focused"
				if i == 1 {
					mode, kind = "restart-ranked", "full"
				}
				turn, name, want, e := fx.render(i-1, model, cp, session, used, mode, format, historicalPool(h, cp))
				// The archived estimator used "full" for both populations.
				if turn.Economy != nil && turn.Economy.Mode == "resend" {
					turn.Economy.Mode = "full"
				}
				if e != nil || r.Arm != mode || r.Format != turn.Format || r.PromptDigest != turn.Digest || r.PromptTokens != turn.Tokens || r.Remaining != turn.TokenLimit || r.Reused != turn.Reused || r.Sent != len(turn.Sources) || !reflect.DeepEqual(r.Estimate, turn.Economy) || h != nil && i > 1 && r.Estimate == nil {
					t.Fatal("selection", provider, format, i, e)
				}
				if e = os.WriteFile(filepath.Join(fx.work, name), []byte(want), 0600); e != nil {
					t.Fatal(e)
				}
				digest, e := workspace.ArtifactDigest(fx.work)
				if e != nil || digest != r.WorkspaceDigest || r.Digest != sum([]byte(want)) || r.Status != "passed" || r.Decision != "READY" {
					t.Fatal("artifact", provider, format, i, e)
				}
				estimated := r.EstimatedUSD
				if e = r.charge(); e != nil || !reflect.DeepEqual(estimated, r.EstimatedUSD) || provider == "codex" && r.ReportedUSD != nil {
					t.Fatal("usage", e)
				}
				cost := r.ReportedUSD
				if provider == "codex" {
					cost = r.EstimatedUSD
				}
				if cost == nil || *cost <= 0 {
					t.Fatal("cost")
				}
				spent += *cost
				if format == "auto" {
					held = append(held, r)
				}
				if r.Sent == records {
					kind = "full"
				}
				history.Rows = append(history.Rows, contextpack.Observation{ID: session + "-" + strconv.Itoa(i), Workload: "release", Model: model, Basis: basis, Format: r.Format, Mode: kind, USD: *cost, Verified: true})
				if format == "auto" && i == 1 {
					training = history
					training.Rows = slices.Clone(history.Rows)
				}
				cp, e = turn.Confirm(session)
				if e != nil {
					t.Fatal(e)
				}
				used += turn.Tokens + int(*r.Tokens.Output)
			}
		}
		if spent > 10 {
			t.Fatal("budget", provider, spent)
		}
		checkHeldOutRelease(t, model, training, held)
		t.Log(provider, spent)
	}
	if dec.Decode(new(restartRecord)) != io.EOF {
		t.Fatal("unexpected data")
	}
}

// historicalPool reconstructs the original mixed estimator exclusively for
// the frozen campaign. Keep the production ledger and its labels untouched.
func historicalPool(h *contextpack.History, cp *contextpack.Checkpoint) *contextpack.History {
	if h == nil || cp == nil {
		return h
	}
	copyHistory := *h
	copyHistory.Rows = slices.Clone(h.Rows)
	for i, r := range copyHistory.Rows {
		if r.Mode == "full" {
			copyHistory.Rows[i].Mode = "resend"
		}
	}
	return &copyHistory
}
