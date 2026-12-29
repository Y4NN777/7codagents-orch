package agentzero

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
)

func TestScope(t *testing.T) {
	expires := time.Now().Truncate(time.Second).Add(time.Hour)
	a := Adapter{session: bridge.Session{Bound: true, Version: 1, Grant: "grant", Mission: "m", Revision: 2, Agent: "codex", Assignment: "a", Expires: expires.Unix()}}
	g := mediation.Grant{ID: "grant", Mission: "m", Revision: 2, Host: "codex", Assignment: "a", Expires: expires}
	if !a.Bound(g) {
		t.Fatal("matching grant")
	}
	g.Expires = expires.Add(time.Second)
	if a.Bound(g) {
		t.Fatal("longer expiry")
	}
	g.Expires = expires
	g.Mission = "wrong"
	if a.Bound(g) {
		t.Fatal("wrong mission")
	}
}

func TestLiveCapture(t *testing.T) {
	bin, gen := os.Getenv("ORCHBRIDGE_BIN"), os.Getenv("ORCHBRIDGE_TEST_GENERATION")
	if bin == "" || gen == "" {
		t.Skip("requires dedicated offline Agent Zero fixture")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 160*time.Second)
	defer cancel()
	id := fmt.Sprintf("orch-%d", time.Now().UnixNano())
	scope := []string{"qualification", gen, id, "codex", "capture", "M", "2"}
	command := func(verb string, extra ...string) *exec.Cmd {
		return exec.CommandContext(ctx, bin, append(append([]string{verb}, scope...), extra...)...)
	}
	input := fmt.Sprintf(`{"label":"%s"}`, id)
	hash := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(input)))
	expires := time.Now().Truncate(time.Second).Add(5 * time.Minute)
	if e := command("session-issue", fmt.Sprint(expires.Unix()), "B", "browser.capture", hash).Run(); e != nil {
		t.Fatal("issue", e)
	}
	defer func() {
		if e := command("session-revoke").Run(); e != nil {
			t.Error("revoke", e)
		}
	}()
	server := command("serve-session")
	stdout, e := server.StdoutPipe()
	if e != nil {
		t.Fatal(e)
	}
	if e = server.Start(); e != nil {
		t.Fatal(e)
	}
	defer func() { server.Process.Signal(os.Interrupt); server.Wait() }()
	var ready struct{ Socket string }
	if e = json.NewDecoder(stdout).Decode(&ready); e != nil {
		t.Fatal(e)
	}
	client, e := bridge.New(ready.Socket)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = client.Open(ctx); e != nil {
		t.Fatal("open", e)
	}
	a, e := Connect(ctx, ready.Socket, "qualification", gen)
	if e != nil {
		t.Fatal(e)
	}
	dir := t.TempDir()
	db, e := sqlite.Open(filepath.Join(dir, "orch.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	p := policy.Profile{Version: 1, MaxAttempts: 1, TimeoutSeconds: 45, RequireIsolation: true, WorkspaceRoot: dir, Rules: []policy.Rule{{Actor: policy.Controller, Action: policy.Invoke, Resource: "browser.capture@" + a.Fingerprint(), Effect: policy.Allow}}}
	m, e := mission.New("M", mission.Goal{Statement: "Capture fixture", Criteria: []mission.Criterion{{ID: "C", Statement: "verified JPEG", Mandatory: true}}, Constraints: []string{p.Bind()}}, time.Now())
	if e != nil {
		t.Fatal(e)
	}
	if _, e = db.CreateMission(ctx, m); e != nil {
		t.Fatal(e)
	}
	if _, _, e = db.Transition(ctx, "M", 1, mission.Ready, "", time.Now()); e != nil {
		t.Fatal(e)
	}
	g := mediation.Grant{Version: 1, ID: id, Mission: "M", Revision: 2, Host: "codex", Assignment: "capture", Expires: expires, Provider: a.Fingerprint(), Budget: 10, Reserve: 5, Calls: []mediation.Call{{Tool: "browser.capture", Input: hash}}}
	service, e := mediation.Open(ctx, db, g, a, func() bool { return true })
	if e != nil {
		t.Fatal(e)
	}
	if _, e = service.Invoke(ctx, "browser.capture", "wrong"); e == nil {
		t.Fatal("changed input allowed")
	}
	result, e := service.Invoke(ctx, "browser.capture", input)
	if e != nil {
		t.Fatal("capture", e)
	}
	file, e := os.ReadFile(filepath.Join(dir, id, "capture.jpg"))
	if e != nil || result.Value != fmt.Sprintf("sha256:%x", sha256.Sum256(file)) {
		t.Fatal("artifact", e)
	}
	if _, e = service.Invoke(ctx, "browser.capture", input); e == nil {
		t.Fatal("replayed")
	}
	d, e := db.Dispatch(ctx, id)
	if e != nil || d.State != "verified" {
		t.Fatal(d.State, e)
	}
	t.Log("verified receipt", result.Value, len(file), "bytes")
}
