package mediation

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/policy"
	"github.com/Y4NN777/7codagents-orch/internal/provider"
	"github.com/Y4NN777/7codagents-orch/internal/store/sqlite"
)

func TestGrant(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := sqlite.Open(filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	b, err := os.ReadFile("../../providers/reference.sh")
	if err != nil {
		t.Fatal(err)
	}
	a, err := provider.New(b)
	if err != nil {
		t.Fatal(err)
	}
	p := policy.Profile{Version: 1, MaxAttempts: 2, TimeoutSeconds: 10, WorkspaceRoot: dir, RequireIsolation: true}
	for _, op := range []string{provider.Upper, provider.Digest} {
		action := policy.Invoke
		if op == provider.Upper {
			action = policy.Delegate
		}
		p.Rules = append(p.Rules, policy.Rule{Actor: policy.Controller, Action: action, Resource: op + "@" + a.Fingerprint(), Effect: policy.Allow})
	}
	m, err := mission.New("M", mission.Goal{Statement: "greet", Criteria: []mission.Criterion{{ID: "C", Statement: "greeting", Mandatory: true}}, Constraints: []string{p.Bind()}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.CreateMission(ctx, m); err != nil {
		t.Fatal(err)
	}
	if _, _, err = db.Transition(ctx, "M", 1, mission.Ready, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	g := Grant{Version: 1, ID: "demo", Mission: "M", Revision: 2, Host: "codex", Assignment: "greet", Provider: a.Fingerprint(), Expires: time.Now().Add(time.Minute), Budget: 10, Reserve: 5, Calls: []Call{{provider.Upper, digest("Hello")}, {provider.Digest, digest("HELLO")}}}
	active := true
	open := func(g Grant) *Service {
		s, e := Open(ctx, db, g, a, func() bool { return active })
		if e != nil {
			t.Fatal(e)
		}
		return s
	}
	s := open(g)
	if len(s.Tools(ctx)) != 2 {
		t.Fatal("missing capabilities")
	}
	if _, e := s.Invoke(ctx, provider.Upper, "wrong"); e == nil {
		t.Fatal("changed input")
	}
	wrong := g
	wrong.Run = "M-run-1"
	if _, e := Open(ctx, db, wrong, a, func() bool { return true }); e == nil {
		t.Fatal("no active parent")
	}
	if os.Getenv("ORCH_VERIFY_ISOLATION") != "1" {
		return
	}
	first, e := s.Invoke(ctx, provider.Upper, "Hello")
	if e != nil || first.Value != "HELLO" {
		t.Fatal(first, e)
	}
	s = open(g)
	if _, e := s.Invoke(ctx, provider.Upper, "Hello"); e == nil {
		t.Fatal("replayed")
	}
	active = false
	if _, e := s.Invoke(ctx, provider.Digest, "HELLO"); e == nil || len(s.Tools(ctx)) != 0 {
		t.Fatal("revocation")
	}
	active = true
	second, e := s.Invoke(ctx, provider.Digest, "HELLO")
	if e != nil || second.Value != digest("HELLO") || len(s.Tools(ctx)) != 0 {
		t.Fatal(second, e)
	}
	d, e := db.Dispatch(ctx, "demo.2")
	if e != nil || d.State != "verified" || d.Budget.Remaining != 0 {
		t.Fatal(d, e)
	}
}
