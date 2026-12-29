//go:build agentzero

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
	"github.com/Y4NN777/7codagents-orch/internal/store/sqlite"
	bridge "github.com/Y4NN777/7orchbridge/sdk/go"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestNativeMCP(t *testing.T)       { nativeMCP(t, false) }
func TestNativeMCPCancel(t *testing.T) { nativeMCP(t, true) }
func nativeMCP(t *testing.T, interrupt bool) {
	bin, gen, serverBin := os.Getenv("ORCHBRIDGE_BIN"), os.Getenv("ORCHBRIDGE_TEST_GENERATION"), os.Getenv("ORCH_MCP_BINARY")
	if bin == "" || gen == "" || serverBin == "" {
		t.Skip("requires offline Agent Zero, MCP and Bubblewrap")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()
	root := t.TempDir()
	id := fmt.Sprintf("mcp-%d", time.Now().UnixNano())
	scope := []string{"qualification", gen, id, "claude-code", "capture", "M", "2"}
	command := func(verb string, args ...string) *exec.Cmd {
		return exec.CommandContext(ctx, bin, append(append([]string{verb}, scope...), args...)...)
	}
	input := fmt.Sprintf(`{"label":"%s"}`, id)
	hash := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(input)))
	expiry := time.Now().Truncate(time.Second).Add(5 * time.Minute)
	if e := command("session-issue", fmt.Sprint(expiry.Unix()), "B", "browser.capture", hash).Run(); e != nil {
		t.Fatal(e)
	}
	defer func() {
		if e := command("session-revoke").Run(); e != nil {
			t.Error("revoke", e)
		}
	}()
	svc := command("serve-session")
	stdout, e := svc.StdoutPipe()
	if e != nil {
		t.Fatal(e)
	}
	if e = svc.Start(); e != nil {
		t.Fatal(e)
	}
	defer func() { svc.Process.Signal(os.Interrupt); svc.Wait() }()
	var ready struct{ Socket string }
	if e = json.NewDecoder(stdout).Decode(&ready); e != nil {
		t.Fatal(e)
	}
	bridgeClient, e := bridge.New(ready.Socket)
	if e != nil {
		t.Fatal(e)
	}
	session, e := bridgeClient.Open(ctx)
	if e == bridge.ErrUnknown {
		t.Log("bind response unknown, observing the original session once")
		session, e = bridgeClient.Observe(ctx)
	}
	if e != nil {
		t.Fatal(e)
	}
	fp := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte("7orchbridge/browser.capture/v1/qualification/"+gen)))
	state := filepath.Join(root, "db")
	db, e := sqlite.Open(state)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	p := policy.Profile{Version: 1, MaxAttempts: 1, TimeoutSeconds: 45, RequireIsolation: true, WorkspaceRoot: root, Rules: []policy.Rule{{Actor: policy.Controller, Action: policy.Invoke, Resource: "browser.capture@" + fp, Effect: policy.Allow}}}
	m, e := mission.New("M", mission.Goal{Statement: "Capture offline page", Criteria: []mission.Criterion{{ID: "C", Statement: "JPEG", Mandatory: true}}, Constraints: []string{p.Bind()}}, time.Now())
	if e != nil {
		t.Fatal(e)
	}
	if _, e = db.CreateMission(ctx, m); e != nil {
		t.Fatal(e)
	}
	if _, _, e = db.Transition(ctx, "M", 1, mission.Ready, "", time.Now()); e != nil {
		t.Fatal(e)
	}
	write := func(name string, v any) string {
		path := filepath.Join(root, name)
		b, e := json.Marshal(v)
		if e != nil || os.WriteFile(path, b, 0600) != nil {
			t.Fatal("fixture", name)
		}
		return path
	}
	descriptor := write("bridge.json", map[string]any{"version": 1, "instance": "qualification", "generation": gen, "socket": ready.Socket})
	grant := write("grant.json", mediation.Grant{Version: 1, ID: id, Mission: "M", Revision: 2, Host: "claude-code", Assignment: "capture", Expires: expiry, Provider: fp, Budget: 1, Reserve: 1, Calls: []mediation.Call{{Tool: "browser.capture", Input: hash}}})
	sockDir, e := os.MkdirTemp("/tmp", "orch-native-")
	if e != nil {
		t.Fatal(e)
	}
	socket := filepath.Join(sockDir, "broker.sock")
	defer os.Remove(sockDir)
	defer os.Remove(socket)
	controller := exec.CommandContext(ctx, serverBin, "--db", state, "--grant", grant, "--provider", descriptor, "--listen", socket)
	if e = controller.Start(); e != nil {
		t.Fatal(e)
	}
	defer func() { controller.Process.Kill(); controller.Wait() }()
	for i := 0; i < 500; i++ {
		if _, e = os.Stat(socket); e == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if e != nil {
		t.Fatal("broker", e)
	}
	relay := exec.CommandContext(ctx, "/usr/bin/bwrap", "--unshare-all", "--die-with-parent", "--cap-drop", "ALL", "--ro-bind", "/usr", "/usr", "--symlink", "usr/lib", "/lib", "--symlink", "usr/lib64", "/lib64", "--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp", "--ro-bind", serverBin, "/orch-mcp", "--ro-bind", sockDir, "/channel", "--clearenv", "--", "/orch-mcp", "--connect", "/channel/broker.sock")
	client := mcp.NewClient(&mcp.Implementation{Name: "isolated", Version: "1"}, nil)
	cs, e := client.Connect(ctx, &mcp.CommandTransport{Command: relay}, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer cs.Close()
	list, e := cs.ListTools(ctx, nil)
	if e != nil || len(list.Tools) != 1 || list.Tools[0].Name != "browser_capture" {
		t.Fatal("discovery", e)
	}
	call := func(value string) string {
		r, e := cs.CallTool(ctx, &mcp.CallToolParams{Name: "browser_capture", Arguments: map[string]any{"input": value}})
		if e != nil || r.IsError {
			return ""
		}
		var out mediation.Output
		if len(r.Content) != 1 || json.Unmarshal([]byte(r.Content[0].(*mcp.TextContent).Text), &out) != nil || out.Operation != id {
			t.Fatal("receipt")
		}
		return out.Value
	}
	if call("wrong") != "" {
		t.Fatal("changed input")
	}
	if interrupt {
		live, disconnect := context.WithCancel(ctx)
		defer disconnect()
		returned := make(chan error, 1)
		go func() {
			_, err := cs.CallTool(live, &mcp.CallToolParams{Name: "browser_capture", Arguments: map[string]any{"input": input}})
			returned <- err
		}()
		wait := func(want string) {
			t.Helper()
			var state string
			for range 180 {
				page, err := bridgeClient.Events(ctx, session.ID, 0, 10)
				if err != nil {
					t.Fatal("events", err)
				}
				if n := len(page.Events); n > 0 {
					event := page.Events[n-1]
					if event.Operation != id {
						t.Fatal("wrong operation")
					}
					state = event.State
					if state == want {
						return
					}
					if state != "dispatching" && state != "cancel_requested" {
						break
					}
				}
				time.Sleep(250 * time.Millisecond)
			}
			t.Fatal("expected", want, "got", state)
		}
		wait("dispatching")
		disconnect()
		if err := <-returned; err == nil {
			t.Fatal("MCP returned success after interruption")
		}
		wait("cancelled")
		if _, err := os.Stat(filepath.Join(root, id, "capture.jpg")); !os.IsNotExist(err) {
			t.Fatal("unexpected artifact", err)
		}
		d, err := db.Dispatch(ctx, id)
		if err != nil || d.State == "verified" || d.Budget == nil || d.Budget.Remaining != 0 {
			t.Fatal("unconfirmed settlement", d.State, err)
		}
		if call(input) != "" {
			t.Fatal("cancelled request replayed")
		}
		t.Log("MCP cancellation acknowledged by native runtime, reservation retained", d.State)
		return
	}
	result := call(input)
	data, e := os.ReadFile(filepath.Join(root, id, "capture.jpg"))
	if e != nil || result != fmt.Sprintf("sha256:%x", sha256.Sum256(data)) {
		t.Fatal("artifact", e)
	}
	if call(input) != "" {
		t.Fatal("replay")
	}
	d, e := db.Dispatch(ctx, id)
	if e != nil || d.State != "verified" || d.Budget.Remaining != 0 {
		t.Fatal("dispatch", e)
	}
	t.Log("verified", result, len(data), "bytes")
}
