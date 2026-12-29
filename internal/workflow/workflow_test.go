package workflow

import (
	"context"
	"errors"
	"github.com/Y4NN777/7codagents-orch/internal/policy"
	"testing"
)

func profile(t *testing.T, tools ...string) policy.Profile {
	p := policy.Profile{Version: 1, MaxAttempts: 1, TimeoutSeconds: 30, WorkspaceRoot: t.TempDir(), RequireIsolation: true, NoNetwork: true}
	for _, tool := range tools {
		p.Rules = append(p.Rules, policy.Rule{Actor: policy.Controller, Action: policy.Invoke, Resource: tool, Effect: policy.Allow})
	}
	return p
}
func TestWorkflows(t *testing.T) {
	p := profile(t, "replace", "contains")
	spec := Spec{Version: 1, ID: "W", Input: "red", Steps: []Step{{Tool: "replace", Match: "red", With: "green"}, {Tool: "contains", Match: "green"}}}
	r, err := Run(context.Background(), p, spec)
	if err != nil || !r.Passed || len(r.Steps) != 2 || r.Steps[0].Output != r.Steps[1].Input {
		t.Fatal(r, err)
	}
	denied := profile(t, "replace")
	if r, err := Run(context.Background(), denied, spec); !errors.Is(err, policy.ErrDenied) || len(r.Steps) != 0 {
		t.Fatal(r, err)
	}
	spec.Steps[1].Match = "missing"
	if r, err := Run(context.Background(), p, spec); err == nil || r.Passed {
		t.Fatal(r, err)
	}
	spec.Steps[0].Tool = "unknown"
	if _, err := Run(context.Background(), p, spec); err == nil {
		t.Fatal("unknown tool accepted")
	}
}
