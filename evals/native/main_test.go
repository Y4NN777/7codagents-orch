package main

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Y4NN777/7codagents-orch/internal/workspace"
)

func TestPricing(t *testing.T) {
	for _, tc := range []struct {
		in, cache, out int64
		want           float64
	}{{1000, 500, 100, 0.00023}, {1, 2, 1, -1}, {1, 0, -1, -1}} {
		n := estimate(tc.in, tc.cache, tc.out)
		if tc.want < 0 {
			if n != nil {
				t.Fatal("invalid counters")
			}
		} else if n == nil || math.Abs(*n-tc.want) > 1e-10 {
			t.Fatal(n)
		}
	}
}
func TestFrozenFixture(t *testing.T) {
	root := t.TempDir()
	src, g, err := fixture("../../tests/fixtures/feature-repo", root)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Criteria) != 2 {
		t.Fatal(g)
	}
	a, err := workspace.Materialize(src, filepath.Join(root, "a"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := workspace.Materialize(src, filepath.Join(root, "b"))
	if err != nil || a.Revision != b.Revision {
		t.Fatal(err, a, b)
	}
	if os.Getenv("ORCH_VERIFY_ISOLATION") != "1" {
		return
	}
	if err := preflight(src, g, root); err != nil {
		t.Fatal(err)
	}
}

func TestMissingUsage(t *testing.T) {
	tr := trial{Provider: "codex"}
	tr.observe(map[string]any{"usage": map[string]any{"input_tokens": 10, "output_tokens": 1}})
	if tr.EstimatedUSD != nil || tr.ReportedUSD != nil {
		t.Fatal("invented cost")
	}
	tr = trial{Provider: "codex"}
	payload := map[string]any{"usage": map[string]any{"input_tokens": 10, "cached_input_tokens": 1, "output_tokens": 1}}
	tr.observe(payload)
	if tr.EstimatedUSD == nil {
		t.Fatal("missing estimate")
	}
	tr.observe(payload)
	if tr.EstimatedUSD != nil {
		t.Fatal("ambiguous usage")
	}
}

func TestSeparateTrials(t *testing.T) {
	t.Setenv("ORCH_EVAL_ROOT", filepath.Join(t.TempDir(), "trial"))
	run := func() string {
		root, err := trialRoot()
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(root)
		src, _, err := fixture("../../tests/fixtures/feature-repo", root)
		if err != nil {
			t.Fatal(err)
		}
		ws, err := workspace.Materialize(src, filepath.Join(root, "work"))
		if err != nil {
			t.Fatal(err)
		}
		return ws.Revision
	}
	if run() != run() {
		t.Fatal("different initial revisions")
	}
}

func TestComparison(t *testing.T) {
	price := 0.10
	var runs []trial
	for _, arm := range []string{"direct", "managed", "managed", "direct"} {
		runs = append(runs, trial{Provider: "claude-code", Arm: arm, Status: "passed", Revision: "frozen", Decision: "READY", Digest: "sha256:" + strings.Repeat("a", 64), Milliseconds: 1000, ReportedUSD: &price, Results: 1})
	}
	runs[1].Status = "failed"
	runs[1].Digest = ""
	s, err := compare(runs)
	if err != nil || s.Managed.Passed != 1 || s.Managed.USDPerSuccess == nil || *s.Managed.USDPerSuccess != 0.20 {
		t.Fatal(s, err)
	}
	runs[2].ReportedUSD = nil
	s, err = compare(runs)
	if err != nil || s.Managed.USDPerSuccess != nil || s.Managed.USD != nil {
		t.Fatal("unknown charge treated as zero")
	}
	runs[2].Revision = "other"
	if _, err := compare(runs); err == nil {
		t.Fatal("mixed revisions")
	}
}

func TestSummaryRejectsInvalidEvidence(t *testing.T) {
	data, err := os.ReadFile("../results/claude-code.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	first, rest, ok := bytes.Cut(data, []byte("\n"))
	if !ok {
		t.Fatal("expected four trial records")
	}
	for _, tc := range []struct {
		name, key string
		value     any
	}{
		{"missing duration", "Milliseconds", nil},
		{"zero duration", "Milliseconds", 0},
		{"negative duration", "Milliseconds", -1},
		{"missing digest", "Digest", nil},
		{"wrong algorithm", "Digest", "sha512:" + strings.Repeat("a", 64)},
		{"short digest", "Digest", "sha256:" + strings.Repeat("a", 63)},
		{"trailing data", "Digest", "sha256:" + strings.Repeat("a", 65)},
		{"non-hex digest", "Digest", "sha256:" + strings.Repeat("g", 64)},
		{"uppercase digest", "Digest", "sha256:" + strings.Repeat("A", 64)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var record map[string]any
			if err := json.Unmarshal(first, &record); err != nil {
				t.Fatal(err)
			}
			if tc.value == nil {
				delete(record, tc.key)
			} else {
				record[tc.key] = tc.value
			}
			var in, out bytes.Buffer
			if err := json.NewEncoder(&in).Encode(record); err != nil {
				t.Fatal(err)
			}
			in.Write(rest)
			if err := summarize(&in, &out); err == nil || out.Len() != 0 {
				t.Fatalf("invalid trial produced a summary (error %v, bytes %d)", err, out.Len())
			}
		})
	}
}

func TestPublishedSummaries(t *testing.T) {
	for _, provider := range []string{"claude-code", "codex"} {
		data, err := os.ReadFile("../results/" + provider + ".jsonl")
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err := summarize(bytes.NewReader(data), &out); err != nil {
			t.Fatal(err)
		}
		var s comparison
		if err := json.Unmarshal(out.Bytes(), &s); err != nil {
			t.Fatal(err)
		}
		if s.Provider != provider || s.Direct.Passed != 2 || s.Managed.Passed != 2 || s.Direct.USDPerSuccess == nil || s.Managed.USDPerSuccess == nil {
			t.Fatal(s)
		}
	}
}
