package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/cli"
	"github.com/Y4NN777/7codagents-orch/internal/host"
	"github.com/Y4NN777/7codagents-orch/internal/host/claude"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/mixed"
	"github.com/Y4NN777/7codagents-orch/internal/policy"
	"github.com/Y4NN777/7codagents-orch/internal/verification"
	"github.com/Y4NN777/7codagents-orch/internal/workspace"
)

const limit = 90 * time.Second

type usage struct {
	Input   *int64 `json:"input_tokens"`
	Output  *int64 `json:"output_tokens"`
	Cached  *int64 `json:"cached_input_tokens,omitempty"`
	Read    *int64 `json:"cache_read_input_tokens,omitempty"`
	Created *int64 `json:"cache_creation_input_tokens,omitempty"`
}
type trial struct {
	Long                                      *longRecord `json:"long,omitempty"`
	Chain                                     *chain      `json:"chain,omitempty"`
	Provider, Arm, Revision, Decision, Digest string
	Status                                    string
	Milliseconds                              int64
	Tokens                                    usage
	ReportedUSD                               *float64
	EstimatedUSD                              *float64
	Results                                   int
}

func (t *trial) observe(payload map[string]any) {
	t.Results++
	if t.Results != 1 {
		t.ReportedUSD = nil
		t.EstimatedUSD = nil
		t.Tokens = usage{}
		return
	}
	data, _ := json.Marshal(payload)
	var r struct {
		Usage usage
		Cost  *float64 `json:"total_cost_usd"`
	}
	if json.Unmarshal(data, &r) != nil {
		return
	}
	t.ReportedUSD, t.Tokens = r.Cost, r.Usage
	u := r.Usage
	if t.Provider == "codex" && u.Input != nil && u.Cached != nil && u.Output != nil {
		t.EstimatedUSD = estimate(*u.Input, *u.Cached, *u.Output)
	}
}
func (t *trial) direct(h host.Host, src, dst string, g mission.Goal) error {
	ws, err := workspace.Materialize(src, dst)
	if err != nil {
		return err
	}
	t.Revision = ws.Revision
	base, err := workspace.ArtifactDigest(dst)
	if err != nil {
		return err
	}
	handle, events, err := h.Start(host.LaunchSpec{MissionID: "M", AssignmentID: "child", RunID: "M-run-1", Attempt: 1, Workspace: dst, Prompt: prompt, Deadline: time.Now().Add(limit)})
	if err != nil {
		return err
	}
	ok := false
	for e := range events {
		switch e.Type {
		case "run.result":
			t.observe(e.Payload)
		case host.EventRunTerminated:
			ok = e.Payload["outcome"] == "exited" && e.Payload["result"] == "success"
		}
	}
	if err := h.Stop(handle); err != nil {
		return err
	}
	if !ok {
		return errors.New("direct host failed")
	}
	t.Digest, err = mixed.Digest(dst, "greet.sh")
	if err != nil {
		return err
	}
	report, err := verification.Native(workspace.Artifact{Revision: t.Revision, Digest: base}).Run(context.Background(), dst, g)
	t.Decision = report.Decision
	return err
}
func (t *trial) profile(root string) policy.Profile {
	p := policy.Profile{Version: 1, MaxAttempts: 1, TimeoutSeconds: int(limit.Seconds()), WorkspaceRoot: root, AllowUnknownCost: true, RequireIsolation: true}
	for _, action := range []string{policy.Launch, policy.Verify, policy.Review} {
		p.Rules = append(p.Rules, policy.Rule{Actor: policy.Operator, Action: action, Resource: t.Provider, Effect: policy.Allow})
	}
	p.Rules = append(p.Rules, policy.Rule{Actor: policy.Controller, Action: policy.Delegate, Resource: t.Provider, Effect: policy.Allow}, policy.Rule{Actor: policy.Controller, Action: policy.Invoke, Resource: "file.digest", Effect: policy.Allow})
	return p
}
func (t *trial) managed(app *cli.App, root, src, dst string, g mission.Goal) error {
	app.DBPath = filepath.Join(root, "state.db")
	call := func(args ...string) (map[string]any, error) {
		return invoke(app, append([]string{"mission"}, args...)...)
	}
	p := t.profile(root)
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	path := filepath.Join(root, "policy.json")
	if err := os.WriteFile(path, data, 0600); err != nil {
		return err
	}
	args := []string{"create", "--id", "M", "--goal", g.Statement, "--policy", path}
	for i, c := range g.Criteria {
		args = append(args, "--criterion", c.ID+":"+c.Statement, "--constraint", g.Constraints[i])
	}
	if _, err := call(args...); err != nil {
		return err
	}
	if _, err := call("transition", "--id", "M", "--to", "Ready"); err != nil {
		return err
	}
	text := g.Statement
	if t.Chain != nil {
		rendered, err := t.Chain.context(app, root, t.Chain.Row)
		if err != nil {
			return err
		}
		if g.Statement != statement(t.Chain.Row) {
			return errors.New("goal changed during rendering")
		}
		text = rendered
	}
	file := "greet.sh"
	promptArgs := []string{"--prompt", text}
	if t.Long != nil {
		if err := seedInventory(app.DBPath); err != nil {
			return err
		}
		promptArgs, err = t.Long.preview(app)
		if err != nil {
			return err
		}
		file = t.Long.task.file
	}
	launch := []string{"run", "--id", "M", "--source", src, "--workspace", dst, "--host", t.Provider, "--native-opt-in", "--assignment", "child", "--timeout", limit.String(), "--digest-file", file}
	run, runErr := call(append(launch, promptArgs...)...)
	t.Revision, _ = run["revision"].(string)
	journal, err := call("events", "--id", "M")
	if err != nil {
		return err
	}
	events, _ := journal["events"].([]any)
	for _, raw := range events {
		e, _ := raw.(map[string]any)
		payload, _ := e["payload"].(map[string]any)
		if t.Long != nil && e["type"] == "run.started" && e["source"] == "controller" {
			manifest, _ := payload["context"].(map[string]any)
			t.Long.Linked = manifest["digest"] == t.Long.Digest && manifest["canonical_digest"] == t.Long.Canonical
		}
		if e["type"] == "run.result" {
			t.observe(payload)
		}
		if e["source"] == "controller.mixed" && e["type"] == "operation.completed" && payload["mode"] == "B" {
			t.Digest, _ = payload["digest"].(string)
		}
	}
	if runErr != nil {
		return runErr
	}
	if t.Digest == "" {
		return errors.New("missing direct digest")
	}
	receipt, err := call("verify", "--id", "M", "--expect", "4")
	t.Decision, _ = receipt["decision"].(string)
	if err != nil {
		return err
	}
	id, _ := receipt["receipt_id"].(string)
	if t.Long != nil {
		if err := t.Long.verify(dst, t.Digest); err != nil {
			return err
		}
	}
	var dataOut []byte
	if t.Chain != nil {
		if t.Decision != "READY" || t.Results != 1 {
			return errors.New("incomplete trial")
		}
		if _, err := call("readiness", "--id", "M", "--expect", "4", "--receipt", id); err != nil {
			return err
		}
		dataOut, err = os.ReadFile(filepath.Join(dst, "greet.sh"))
		if err != nil || sum(dataOut) != t.Digest {
			return errors.New("worker digest drift")
		}
		if err := checkScope(src, dst, dataOut); err != nil {
			return err
		}
		if err := schedule(app, root, "providers/reference.sh", dataOut, t.Digest); err != nil {
			return err
		}
		t.Chain.Scheduled = true
	}
	_, err = call("approve", "--id", "M", "--expect", "4", "--receipt", id)
	if err == nil && t.Chain != nil && t.Provider == "claude-code" {
		return publish(os.Getenv("ORCH_HANDOFF"), dataOut)
	}
	return err
}
func (t *trial) run() error {
	root, err := trialRoot()
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	var src string
	var g mission.Goal
	if t.Long != nil {
		t.Long.task, err = longFixture(root, t.Long.Stage-1, t.Long.parent)
		src, g = t.Long.task.src, t.Long.task.goal
	} else {
		src, g, err = fixture("tests/fixtures/feature-repo", root)
	}
	if err != nil {
		return err
	}
	if t.Chain != nil {
		if err := t.Chain.prepare(t.Provider, src, os.Getenv("ORCH_HANDOFF"), os.Getenv("ORCH_PARENT_DIGEST"), &g); err != nil {
			return err
		}
	}
	if err := preflight(src, g, root); err != nil {
		return err
	}
	if t.Provider == "codex" {
		cfg, err := os.ReadFile(filepath.Join(os.Getenv("ORCH_CODEX_HOME"), "config.toml"))
		if err != nil || string(cfg) != "model = \"gpt-5.6-luna\"\nmodel_reasoning_effort = \"low\"\n" {
			return errors.New("expected pinned Codex trial profile")
		}
	}
	app := cli.New(io.Discard, io.Discard)
	app.Claude = claude.New(claude.Options{PermissionMode: "acceptEdits", IsolationPath: os.Getenv("ORCH_ISOLATION")})
	h := app.Codex
	if t.Provider == "claude-code" {
		h = app.Claude
	}
	if h.Probe().Launch == host.Unsupported {
		return errors.New("unsupported host")
	}
	dst := filepath.Join(root, "work")
	start := time.Now()
	defer func() { t.Milliseconds = time.Since(start).Milliseconds() }()
	if t.Arm == "direct" {
		return t.direct(h, src, dst, g)
	}
	return t.managed(app, root, src, dst, g)
}
func main() {
	if len(os.Args) == 2 && (os.Args[1] == "--holdout-long" || os.Args[1] == "--holdout-workload") {
		replay := holdoutLong
		if os.Args[1] == "--holdout-workload" {
			replay = holdoutWorkload
		}
		if err := replay(os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "--audit-restarts" {
		if err := auditRestart(os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 3 && os.Args[1] == "--learn" {
		if err := learn(os.Stdin, os.Stdout, os.Args[2]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 4 && os.Args[1] == "--live-restart" {
		if err := restart(os.Args[2], os.Args[3], os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "--audit-sessions" {
		if err := auditSessions(os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 4 && os.Args[1] == "--live-session" {
		if err := runSession(os.Args[2], os.Args[3], os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "--audit-long" {
		if err := auditLong(os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 4 && os.Args[1] == "--example-long" {
		if err := examplesLong(os.Args[2], os.Args[3], os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 4 && os.Args[1] == "--live-long" {
		if err := runLong(os.Args[2], os.Args[3], os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "--audit-matched" {
		if err := matched(os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "--example-contexts" {
		if err := examples(os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "--audit-chain" {
		if err := audit(os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "--summary" {
		if err := summarize(os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) != 4 || os.Args[1] != "--live" || os.Getenv("ORCH_EVAL_CONFIRM") != "YES" || (os.Args[2] != "codex" && os.Args[2] != "claude-code") || (os.Args[3] != "direct" && os.Args[3] != "managed" && os.Args[3] != "json" && os.Args[3] != "toon") {
		fmt.Fprintln(os.Stderr, "requires ORCH_EVAL_CONFIRM=YES and --live {codex|claude-code} {direct|managed|json|toon}")
		os.Exit(2)
	}
	t := trial{Provider: os.Args[2], Arm: os.Args[3], Status: "failed"}
	if t.Arm == "json" || t.Arm == "toon" {
		t.Chain = &chain{Format: t.Arm}
	}
	err := t.run()
	if err == nil && t.Decision == "READY" && t.Results == 1 {
		t.Status = "passed"
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
	if err := json.NewEncoder(os.Stdout).Encode(t); err != nil || t.Status != "passed" {
		os.Exit(1)
	}
}

// The tracked workspace marker includes the source path. Reuse the
// path, never its contents. Concurrent runs must not share a trial root.
func trialRoot() (string, error) {
	root := os.Getenv("ORCH_EVAL_ROOT")
	if !filepath.IsAbs(root) || filepath.Clean(root) != root {
		return "", errors.New("set ORCH_EVAL_ROOT to an unused absolute path below a private directory")
	}
	if err := os.Mkdir(root, 0700); err != nil {
		return "", err
	}
	return root, nil
}
