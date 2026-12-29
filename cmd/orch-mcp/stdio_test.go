package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/mediation"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/policy"
	"github.com/Y4NN777/7codagents-orch/internal/provider"
	"github.com/Y4NN777/7codagents-orch/internal/store/sqlite"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestStdio(t *testing.T) {
	bin := os.Getenv("ORCH_MCP_BINARY")
	if bin == "" {
		t.Skip("requires built MCP executable and Bubblewrap")
	}
	root := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db, state, path, script := grantFixture(t, ctx, root, "claude-code")
	digest := func(s string) string { return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(s))) }
	client := mcp.NewClient(&mcp.Implementation{Name: "integration", Version: "1.0.0"}, nil)
	connect := func() *mcp.ClientSession {
		cmd := exec.CommandContext(ctx, bin, "--db", state, "--grant", path, "--provider", script)
		cmd.Dir = root
		cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + root}
		cs, e := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
		if e != nil {
			t.Fatal(e)
		}
		return cs
	}
	cs := connect()
	call := func(name, input string) string {
		r, e := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: map[string]any{"input": input}})
		if e != nil || r.IsError {
			return ""
		}
		var out mediation.Output
		if len(r.Content) != 1 || json.Unmarshal([]byte(r.Content[0].(*mcp.TextContent).Text), &out) != nil || out.Digest != digest(out.Value) {
			t.Fatal("bad result")
		}
		return out.Value
	}
	if call("delegate_uppercase", "changed") != "" || call("delegate_uppercase", "Hello") != "HELLO" {
		t.Fatal("delegation")
	}
	cs.Close()
	// Restart as a trusted broker. The isolated stdio client sees only
	// the executable and a private socket mount, not the controller DB.
	sockDir, e := os.MkdirTemp("/tmp", "mcp-")
	if e != nil {
		t.Fatal(e)
	}
	socket := filepath.Join(sockDir, "service.sock")
	defer os.Remove(sockDir)
	defer os.Remove(socket)
	broker := exec.CommandContext(ctx, bin, "--db", state, "--grant", path, "--provider", script, "--listen", socket)
	broker.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + root}
	if e = broker.Start(); e != nil {
		t.Fatal(e)
	}
	defer func() { broker.Process.Kill(); broker.Wait() }()
	for i := 0; i < 100; i++ {
		if _, e = os.Stat(socket); e == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, e = os.Stat(socket); e != nil {
		t.Fatal("missing broker socket", e)
	}
	relay := exec.CommandContext(ctx, "/usr/bin/bwrap", "--unshare-all", "--die-with-parent", "--cap-drop", "ALL", "--ro-bind", "/usr", "/usr", "--symlink", "usr/lib", "/lib", "--symlink", "usr/lib64", "/lib64", "--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp", "--ro-bind", bin, "/orch-mcp", "--ro-bind", sockDir, "/channel", "--clearenv", "--", "/orch-mcp", "--connect", "/channel/service.sock")
	cs, e = client.Connect(ctx, &mcp.CommandTransport{Command: relay}, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer cs.Close()
	list, e := cs.ListTools(ctx, nil)
	if e != nil || len(list.Tools) != 1 || list.Tools[0].Name != "direct_sha256" {
		t.Fatal("expected one remaining operation", e)
	}
	if call("delegate_uppercase", "Hello") != "" || call("direct_sha256", "HELLO") != digest("HELLO") {
		t.Fatal("direct operation after restart")
	}
	for _, id := range []string{"test.1", "test.2"} {
		d, e := db.Dispatch(ctx, id)
		if e != nil || d.State != "verified" || d.Budget.Remaining != 0 {
			t.Fatal(d, e)
		}
	}
}

func grantFixture(t *testing.T, ctx context.Context, root, host string) (*sqlite.DB, string, string, string) {
	t.Helper()
	state := filepath.Join(root, "controller.db")
	db, e := sqlite.Open(state)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { db.Close() })
	script, e := filepath.Abs("../../providers/reference.sh")
	if e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(script)
	if e != nil {
		t.Fatal(e)
	}
	a, e := provider.New(b)
	if e != nil {
		t.Fatal(e)
	}
	p := policy.Profile{Version: 1, MaxAttempts: 1, TimeoutSeconds: 10, WorkspaceRoot: root, RequireIsolation: true, Rules: []policy.Rule{
		{Actor: policy.Controller, Action: policy.Invoke, Resource: provider.Digest + "@" + a.Fingerprint(), Effect: policy.Allow},
		{Actor: policy.Controller, Action: policy.Delegate, Resource: provider.Upper + "@" + a.Fingerprint(), Effect: policy.Allow},
	}}
	m, e := mission.New("M", mission.Goal{Statement: "greet", Criteria: []mission.Criterion{{ID: "C", Statement: "match", Mandatory: true}}, Constraints: []string{p.Bind()}}, time.Now())
	if e != nil {
		t.Fatal(e)
	}
	if _, e = db.CreateMission(ctx, m); e != nil {
		t.Fatal(e)
	}
	if _, _, e = db.Transition(ctx, "M", 1, mission.Ready, "", time.Now()); e != nil {
		t.Fatal(e)
	}
	digest := func(s string) string { return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(s))) }
	grant := mediation.Grant{Version: 1, ID: "test", Mission: "M", Revision: 2, Assignment: "edit", Host: host, Provider: a.Fingerprint(), Expires: time.Now().Add(time.Minute), Budget: 2, Reserve: 1, Calls: []mediation.Call{{Tool: provider.Upper, Input: digest("Hello")}, {Tool: provider.Digest, Input: digest("HELLO")}}}
	data, _ := json.Marshal(grant)
	path := filepath.Join(root, "grant.json")
	if e = os.WriteFile(path, data, 0600); e != nil {
		t.Fatal(e)
	}
	return db, state, path, script
}
