package main

import (
	"github.com/Y4NN777/7codagents-orch/internal/workspace"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestPricing(t *testing.T) {
	for _, tc := range []struct {
		in, cache, out int64
		want           float64
	}{{1000, 500, 100, 0.0008625}, {1, 2, 1, -1}, {1, 0, -1, -1}} {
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
