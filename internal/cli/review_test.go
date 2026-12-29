package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Y4NN777/7codagents-orch/internal/delivery"
	"github.com/Y4NN777/7codagents-orch/internal/policy"
	"github.com/Y4NN777/7codagents-orch/internal/provider"
	"github.com/Y4NN777/7codagents-orch/internal/workflow"
)

func reviewFixture(w workflow.Spec, outputs ...string) workflow.Report {
	raw, _ := json.Marshal(w)
	r := workflow.Report{Digest: delivery.Digest(raw), Passed: true}
	input := w.Input
	for i, out := range outputs {
		step := workflow.Result{Tool: w.Steps[i].Tool, Action: policy.Invoke, Decision: strings.Repeat("a", 64), Input: delivery.Digest([]byte(input)), Output: delivery.Digest([]byte(out))}
		if step.Tool == provider.Upper || step.Tool == provider.Digest {
			if step.Tool == provider.Upper {
				step.Action = policy.Delegate
			}
			step.Provider = delivery.Digest([]byte("adapter"))
			step.Operation = strings.Repeat(string(rune('a'+i)), 64)
		}
		r.Steps = append(r.Steps, step)
		input = out
	}
	return r
}

func TestReviewDerivation(t *testing.T) {
	w := workflow.Spec{Version: 1, ID: "W", Input: "aéa", Steps: []workflow.Step{{Tool: "replace", Match: "a", With: "b"}, {Tool: provider.Upper}, {Tool: "contains", Match: "B"}, {Tool: provider.Digest}}}
	end := delivery.Digest([]byte("BéA"))
	expected := delivery.Digest([]byte(end))
	fp := delivery.Digest([]byte("adapter"))
	good := reviewFixture(w, "béa", "BéA", "BéA", end)
	if !matchesReview(w, good, fp, expected) {
		t.Fatal("valid transformation")
	}
	for name, r := range map[string]workflow.Report{
		"replacement": reviewFixture(w, "béb", "BéA", "BéA", end),
		"provider":    reviewFixture(w, "béa", "BÉA", "BÉA", end),
		"assertion":   reviewFixture(w, "béa", "BéA", "changed", end),
	} {
		if matchesReview(w, r, fp, expected) {
			t.Error(name, "accepted inconsistent intermediate result")
		}
		r.Passed = false
		r.Steps[3].Output = ""
		if matchesFailure(w, r, fp) {
			t.Error(name, "accepted inconsistent failure prefix")
		}
	}
	good.Steps[3].Operation = good.Steps[1].Operation
	if matchesReview(w, good, fp, expected) {
		t.Error("accepted repeated operation")
	}
	w.Steps[2].Tool = "excludes"
	if matchesReview(w, reviewFixture(w, "béa", "BéA", "BéA", end), fp, expected) {
		t.Error("accepted impossible assertion")
	}
	w.Steps = []workflow.Step{{Tool: "browser-dom"}, {Tool: "contains", Match: "body"}}
	if !matchesReview(w, reviewFixture(w, "body", "body"), "", delivery.Digest([]byte("body"))) {
		t.Error("browser evidence")
	}
	if matchesReview(w, reviewFixture(w, "body", "changed"), "", delivery.Digest([]byte("changed"))) {
		t.Error("assertion changed opaque output")
	}
}

func TestReviewAfterBrowserDigest(t *testing.T) {
	w := workflow.Spec{Version: 1, ID: "W", Input: "page", Steps: []workflow.Step{{Tool: "browser-dom"}, {Tool: provider.Digest}, {Tool: "replace", Match: "sha256:", With: "hash:"}}}
	hash := delivery.Digest([]byte("body"))
	final := strings.Replace(hash, "sha256:", "hash:", 1)
	fp := delivery.Digest([]byte("adapter"))
	expected := delivery.Digest([]byte(final))
	if !matchesReview(w, reviewFixture(w, "body", hash, final), fp, expected) {
		t.Error("lost digest result")
	}
	if matchesReview(w, reviewFixture(w, "body", "wrong", final), fp, expected) {
		t.Error("wrong digest accepted")
	}
	w.Steps[2].Match = "unknown"
	if matchesReview(w, reviewFixture(w, "body", hash, final), fp, expected) {
		t.Error("did not resume derivation")
	}
}
