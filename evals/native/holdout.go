package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"

	"github.com/Y4NN777/7codagents-orch/internal/contextpack"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

type holdoutArm struct {
	USD                 float64 `json:"usd"`
	InputIncludingCache int64   `json:"input_including_cache"`
	CacheRead           int64   `json:"cache_read"`
	CacheCreated        int64   `json:"cache_created,omitempty"`
	Output              int64   `json:"output"`
	Milliseconds        int64   `json:"ms"`
	Order               int     `json:"order"`
}
type holdoutFold struct {
	Provider   string                `json:"provider"`
	Basis      string                `json:"basis"`
	Stage      string                `json:"stage"`
	Selected   string                `json:"selected"`
	Sources    int                   `json:"sources"`
	Training   int                   `json:"training_samples"`
	Prediction float64               `json:"training_usd_per_success"`
	Arms       map[string]holdoutArm `json:"observed_arms"`
}

// Replay the current compiler on reconstructed inputs. Train only on the
// two other stages from this provider, excluding the historical auto arm.
// The held-out price is an observed fixed arm, never a new native trial.
func holdoutLong(in io.Reader, out io.Writer) error {
	const limit = 4 << 20
	data, err := io.ReadAll(io.LimitReader(in, limit+1))
	if err != nil || len(data) > limit {
		return contextpack.ErrHistory
	}
	if err := auditLong(bytes.NewReader(data), io.Discard); err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	var folds []holdoutFold
	for _, provider := range []string{"claude-code", "codex"} {
		model, basis := "claude-haiku-4-5-20251001", "reported"
		if provider == "codex" {
			model, basis = "gpt-5.6-luna", "estimated"
		}
		arms := make([]map[string]holdoutArm, len(columns))
		for i := range arms {
			arms[i] = map[string]holdoutArm{}
		}
		for i := 0; i < 4*len(columns); i++ {
			var t trial
			if err := dec.Decode(&t); err != nil {
				return err
			}
			u := t.Tokens
			a := holdoutArm{InputIncludingCache: *u.Input, Output: *u.Output, Milliseconds: t.Milliseconds, Order: i/len(columns) + 1}
			if provider == "codex" {
				a.USD = *t.EstimatedUSD
				a.CacheRead = *u.Cached
			} else {
				a.USD = *t.ReportedUSD
				a.CacheRead, a.CacheCreated = *u.Read, *u.Created
				a.InputIncludingCache += a.CacheRead + a.CacheCreated
			}
			arms[t.Long.Stage-1][t.Arm] = a
		}
		err := eachLongExample(provider, "/tmp/holdout", func(step int, m mission.Mission, notes []store.Note) error {
			h := contextpack.History{Workload: "catalog", Basis: basis}
			for i, arm := range arms {
				if i == step {
					continue
				}
				for _, format := range []string{"markdown", "json", "toon"} {
					h.Rows = append(h.Rows, contextpack.Observation{ID: fmt.Sprintf("%d-%s", i, format), Model: model, Workload: h.Workload, Basis: basis, Format: format, Mode: "full", USD: arm[format].USD, Verified: true})
				}
			}
			r, err := contextpack.Compile(m, notes, contextpack.Options{Scope: "project", Format: "auto", Budget: 65536, Tokens: contextpack.TokenBudget{Model: model, Window: 128000, Reserve: 8192}, History: &h})
			if err != nil {
				return err
			}
			if len(r.Sources) != records || r.Economy == nil || r.Economy.Samples != len(columns)-1 {
				return contextpack.ErrHistory
			}
			folds = append(folds, holdoutFold{Provider: provider, Basis: basis, Stage: columns[step], Selected: r.Format, Sources: len(r.Sources), Training: len(h.Rows), Prediction: r.Economy.PerSuccess, Arms: arms[step]})
			return nil
		})
		if err != nil {
			return err
		}
	}
	return json.NewEncoder(out).Encode(folds)
}
