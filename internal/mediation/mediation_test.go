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
	"github.com/Y4NN777/7codagents-orch/internal/store"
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

func TestManagedGrant(t *testing.T) {
	for _, name := range []string{"claude-code", "codex"} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			dir := t.TempDir()
			db, e := sqlite.Open(filepath.Join(dir, "managed.db"))
			if e != nil {
				t.Fatal(e)
			}
			defer db.Close()
			b, e := os.ReadFile("../../providers/reference.sh")
			if e != nil {
				t.Fatal(e)
			}
			a, e := provider.New(b)
			if e != nil {
				t.Fatal(e)
			}
			p := policy.Profile{Version: 1, MaxAttempts: 1, TimeoutSeconds: 20, WorkspaceRoot: dir, AllowUnknownCost: true, RequireIsolation: true, Rules: []policy.Rule{
				{Actor: policy.Operator, Action: policy.Launch, Resource: name, Effect: policy.Allow},
				{Actor: policy.Controller, Action: policy.Invoke, Resource: provider.Digest + "@" + a.Fingerprint(), Effect: policy.Allow},
			}}
			now := time.Now()
			m, e := mission.New("M", mission.Goal{Statement: "hash", Criteria: []mission.Criterion{{ID: "C", Statement: "verify", Mandatory: true}}, Constraints: []string{p.Bind()}}, now)
			if e != nil {
				t.Fatal(e)
			}
			if _, e = db.CreateMission(ctx, m); e != nil {
				t.Fatal(e)
			}
			if _, _, e = db.Transition(ctx, "M", 1, mission.Ready, "", now); e != nil {
				t.Fatal(e)
			}
			workspace := filepath.Join(dir, "ws")
			q := policy.Request{Actor: policy.Operator, Action: policy.Launch, Resource: name, Mission: "M", Revision: 2, Workspace: workspace, Input: "base", Attempt: 1, Isolated: true, Subject: "edit", Timeout: 10 * time.Second}
			input := store.HostWorkspace{Root: workspace, Revision: "original", Digest: "base", Request: &q, Native: &store.NativeReservation{Operation: "first", Assignment: "edit", Model: "fixture", Limit: 100, Reserve: 50}}
			parent, run, _, e := db.BeginHostRun(ctx, "M", 2, input, nil, name, now)
			if e != nil {
				t.Fatal(e)
			}
			g := Grant{Version: 1, ID: "grant", Mission: "M", Revision: parent.Revision, Host: name, Run: run.RunID, Assignment: "other", Provider: a.Fingerprint(), Expires: now.Add(time.Minute), Budget: 1, Reserve: 1, Calls: []Call{{provider.Digest, digest("ok")}}}
			active := func() bool { return true }
			if _, e = Open(ctx, db, g, a, active); e == nil {
				t.Fatal("cross assignment")
			}
			g.Assignment = "edit"
			if _, e = Open(ctx, db, g, a, active); e == nil {
				t.Fatal("accepted parent before native session binding")
			}
			if e = db.RecordNativeSession(ctx, "M", run.RunID, "fixture"); e != nil {
				t.Fatal(e)
			}
			s, e := Open(ctx, db, g, a, active)
			if e != nil || len(s.Tools(ctx)) != 1 {
				t.Fatal(e)
			}
			if os.Getenv("ORCH_VERIFY_ISOLATION") == "1" {
				out, e := s.Invoke(ctx, provider.Digest, "ok")
				if e != nil || out.Value != digest("ok") {
					t.Fatal(out, e)
				}
			}
			if _, _, _, e = db.FinishRun(ctx, "M", run.RunID, store.RunResult{Outcome: store.RunExited, Native: &store.NativeResult{Artifact: "done"}}, time.Now()); e != nil {
				t.Fatal(e)
			}
			if _, e = Open(ctx, db, g, a, active); e == nil {
				t.Fatal("finished parent")
			}
		})
	}
}

type boundFixture struct {
	provider.Adapter
	assignment string
}

func (a boundFixture) Bound(g Grant) bool { return g.Assignment == a.assignment }

func TestNativeBinding(t *testing.T) {
	p := policy.Profile{Version: 1, MaxAttempts: 1, TimeoutSeconds: 20, WorkspaceRoot: t.TempDir(), RequireIsolation: true}
	a := boundFixture{assignment: "ticket"}
	g := Grant{ID: "demo", Assignment: "other", Mission: "m", Revision: 2, Provider: a.Fingerprint(), Calls: []Call{{"browser.capture", digest("input")}}}
	p.Rules = []policy.Rule{{Actor: policy.Controller, Action: policy.Invoke, Resource: "browser.capture@" + g.Provider, Effect: policy.Allow}}
	s := Service{adapter: a, grant: g, profile: p, contract: digest("grant")}
	if s.decide(0).Effect != policy.Deny {
		t.Fatal("different assignment")
	}
	s.grant.Assignment = "ticket"
	if s.decide(0).Effect != policy.Allow {
		t.Fatal("matching assignment")
	}
	s.adapter = a.Adapter
	if s.decide(0).Effect != policy.Deny {
		t.Fatal("unbound process")
	}
}

func TestDelegatePolicy(t *testing.T) {
	a := boundFixture{assignment: "ticket"}
	g := Grant{ID: "demo", Assignment: "ticket", Mission: "m", Revision: 2, Provider: a.Fingerprint(), Calls: []Call{{"agent.delegate", digest("input")}}}
	p := policy.Profile{Version: 1, MaxAttempts: 1, TimeoutSeconds: 20, WorkspaceRoot: t.TempDir(), RequireIsolation: true}
	p.Rules = []policy.Rule{{Actor: policy.Controller, Action: policy.Invoke, Resource: "agent.delegate@" + g.Provider, Effect: policy.Allow}}
	s := Service{adapter: a, grant: g, profile: p, contract: digest("grant")}
	if s.decide(0).Effect != policy.Deny {
		t.Fatal("direct invocation authorized delegation")
	}
	s.profile.Rules[0].Action = policy.Delegate
	if s.decide(0).Effect != policy.Allow {
		t.Fatal("scoped delegation denied")
	}
	s.grant.Assignment = "wrong"
	if s.decide(0).Effect != policy.Deny {
		t.Fatal("wrong assignment")
	}
}
