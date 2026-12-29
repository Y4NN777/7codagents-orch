package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
	"unicode/utf8"

	"github.com/Y4NN777/7codagents-orch/internal/cli"
	"github.com/Y4NN777/7codagents-orch/internal/policy"
	"github.com/Y4NN777/7codagents-orch/internal/provider"
	"github.com/Y4NN777/7codagents-orch/internal/workflow"
)

func sum(data []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(data)) }

// The scheduled tool reads the actual worker output as data, never code.
func schedule(app *cli.App, root, script string, data []byte, digest string) error {
	if !utf8.Valid(data) || len(data) > 65536 || !artifactDigest.MatchString(digest) {
		return errors.New("invalid handoff")
	}
	adapter, err := os.ReadFile(script)
	if err != nil {
		return err
	}
	if sum(adapter) != "sha256:1634ae55bd48adaa1d835e733a59b3762c25778ece4c7fd889cbce450098d3b4" {
		return errors.New("unreviewed provider")
	}
	p := policy.Profile{Version: 1, WorkspaceRoot: root, TimeoutSeconds: 15, MaxAttempts: 1, NoNetwork: true, RequireIsolation: true}
	for _, resource := range []string{provider.Digest + "@" + sum(adapter), "contains"} {
		p.Rules = append(p.Rules, policy.Rule{Actor: policy.Controller, Action: policy.Invoke, Resource: resource, Effect: policy.Allow})
	}
	w := workflow.Spec{Version: 1, ID: "audit", Input: string(data), Steps: []workflow.Step{{Tool: provider.Digest}, {Tool: "contains", Match: digest}}}
	profile, spec := filepath.Join(root, "audit-policy.json"), filepath.Join(root, "audit.json")
	for name, obj := range map[string]any{profile: p, spec: w} {
		b, err := json.Marshal(obj)
		if err != nil {
			return err
		}
		if err := os.WriteFile(name, b, 0600); err != nil {
			return err
		}
	}
	args := []string{"--session", "audit", "--profile", profile, "--spec", spec, "--provider", script}
	if _, err := invoke(app, append([]string{"workflow", "schedule", "--at", time.Now().UTC().Format(time.RFC3339)}, args...)...); err != nil {
		return err
	}
	result, err := invoke(app, append([]string{"workflow", "wait"}, args...)...)
	if err != nil {
		return err
	}
	status, err := invoke(app, "workflow", "status", "--session", "audit")
	if err != nil {
		return err
	}
	if result["passed"] != true || status["state"] != "verified" {
		return errors.New("unverified handoff")
	}
	return nil
}
