package sqlite

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Y4NN777/7codagents-orch/internal/store"
)

func TestSettleNative(t *testing.T) {
	t.Run("plain", func(t *testing.T) { checkSettlement(t, false) })
	t.Run("reports", func(t *testing.T) { checkSettlement(t, true) })
}
func checkSettlement(t *testing.T, reports bool) {
	db, path := openTemp(t)
	ctx := context.Background()
	readyMission(t, db, "M")
	spec := store.NativeReservation{Operation: "first", Assignment: "edit", Model: "model", Limit: 100, Reserve: 70}
	w := store.HostWorkspace{Root: "/work", Digest: "base", Native: &spec, Context: &store.ContextManifest{Scope: "project", Format: "markdown", Revision: 2, Model: "model"}}
	_, a, _, err := db.BeginHostRun(ctx, "M", 2, w, nil, "codex", at)
	if err != nil {
		t.Fatal(err)
	}
	receipt := "sha256:" + strings.Repeat("a", 64)
	if db.SettleNative(ctx, "M", a.RunID, receipt, receipt, 30) == nil {
		t.Fatal("active")
	}
	finish := func(run string, cost *int64) {
		t.Helper()
		if err := db.RecordNativeSession(ctx, "M", run, "session"); err != nil {
			t.Fatal(err)
		}
		if _, _, _, err := db.FinishRun(ctx, "M", run, store.RunResult{Outcome: store.RunExited, Native: &store.NativeResult{Cost: cost, Artifact: "after"}}, at); err != nil {
			t.Fatal(err)
		}
	}
	finish(a.RunID, nil)
	turns, err := db.NativeTurns(ctx, "M")
	if err != nil {
		t.Fatal(err)
	}
	binding := turns[0].Binding("M")
	spec.Generation, spec.Session, spec.Operation, spec.Reserve = 1, "session", "second", 60
	w.Digest = "after"
	w.Context.Revision = 4
	w.Context.Inputs = map[string]string{"session-summary": receipt}
	if reports {
		w.Context.Inputs["usage-report"] = receipt
	}
	if _, _, _, err := db.BeginHostRun(ctx, "M", 4, w, nil, "codex", at); !errors.Is(err, store.ErrBudget) {
		t.Fatal(err)
	}
	if db.SettleNative(ctx, "M", a.RunID, receipt, receipt, 30) == nil {
		t.Fatal("wrong binding")
	}
	if err := db.SettleNative(ctx, "M", a.RunID, binding, receipt, 30); err != nil {
		t.Fatal(err)
	}
	other, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if err := other.SettleNative(ctx, "M", a.RunID, binding, receipt, 30); err != nil {
		t.Fatal(err)
	}
	if db.SettleNative(ctx, "M", a.RunID, binding, receipt, 31) == nil {
		t.Fatal("changed amount")
	}
	_, b, _, err := other.BeginHostRun(ctx, "M", 4, w, nil, "codex", at)
	if err != nil {
		t.Fatal(err)
	}
	cost := int64(10)
	finish(b.RunID, &cost)
	turns, err = db.NativeTurns(ctx, "M")
	if err != nil || len(turns) != 2 || turns[0].Bill == nil || turns[0].Bill.Amount != 30 || turns[0].Cost != nil {
		t.Fatal(turns, err)
	}
	binding = turns[1].Binding("M")
	if other.SettleNative(ctx, "M", b.RunID, binding, receipt, 90) == nil {
		t.Fatal("reused invoice")
	}
	if err := db.SettleNative(ctx, "M", b.RunID, binding, "sha256:"+strings.Repeat("b", 64), 90); err != nil {
		t.Fatal(err)
	}
	turns, err = other.NativeTurns(ctx, "M")
	if err != nil || *turns[1].Cost != 10 {
		t.Fatal(err)
	}
	budget, err := store.ProjectNativeBudget("M", turns, true)
	if err != nil || budget.Billed != 120 || budget.Remaining != -20 || budget.Estimated != 0 {
		t.Fatal(budget, err)
	}
	for _, sample := range []struct {
		resume bool
		basis  string
		cost   int64
	}{{false, "billed-codex", 30}, {true, "billed-codex", 90}, {true, "estimated", 10}} {
		q := store.EconomicContext{Scope: "project", Resume: sample.resume}
		if sample.resume {
			if leaked, e := db.EconomicEvidence(ctx, "edit", "model", sample.basis, q); e != nil || len(leaked) > 0 {
				t.Fatal("summary mixed into full resumes", leaked, e)
			}
		}
		q.Summary = sample.resume
		if reports && sample.resume {
			if leaked, e := db.EconomicEvidence(ctx, "edit", "model", sample.basis, q); e != nil || len(leaked) != 0 {
				t.Fatal("reported prompt leaked", leaked, e)
			}
			q.Reports = true
		}
		rows, err := db.EconomicEvidence(ctx, "edit", "model", sample.basis, q)
		if err != nil || len(rows) != 1 || rows[0].Cost != sample.cost {
			t.Fatal(sample, rows, err)
		}
	}
	spec.Operation, spec.Generation, spec.Reserve = "third", 2, 1
	w.Context.Revision = 6
	if _, _, _, err := db.BeginHostRun(ctx, "M", 6, w, nil, "codex", at); !errors.Is(err, store.ErrBudget) {
		t.Fatal(err)
	}
}

func TestBillingReceiptRace(t *testing.T) {
	db, path := openTemp(t)
	ctx := context.Background()
	readyMission(t, db, "M")
	spec := store.NativeReservation{Operation: "first", Assignment: "edit", Model: "model", Limit: 100, Reserve: 70}
	_, a, _, err := db.BeginHostRun(ctx, "M", 2, store.HostWorkspace{Root: "/work", Digest: "base", Native: &spec}, nil, "codex", at)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = db.FinishRun(ctx, "M", a.RunID, store.RunResult{Outcome: store.RunFailed, ExitCode: 1}, at); err != nil {
		t.Fatal(err)
	}
	turns, err := db.NativeTurns(ctx, "M")
	if err != nil {
		t.Fatal(err)
	}
	c := store.Charge{Session: "job.1", Contract: "sha256:" + strings.Repeat("a", 64), Source: "sha256:" + strings.Repeat("b", 64), Amount: 30, Report: fmt.Sprintf("sha256:%x", sha256.Sum256([]byte("{}")))}
	if _, err := db.ScheduleBudget(ctx, "job", c.Contract, 1, 1, 2, 100, 60); err != nil {
		t.Fatal(err)
	}
	if err := db.Reserve(ctx, c.Session, c.Contract); err != nil {
		t.Fatal(err)
	}
	if err := db.PublishDispatch(ctx, c.Session, c.Contract, true, []byte("{}")); err != nil {
		t.Fatal(err)
	}
	peer, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	results := make(chan error, 2)
	go func() { results <- db.SettleNative(ctx, "M", a.RunID, turns[0].Binding("M"), c.Source, c.Amount) }()
	go func() { results <- peer.SettleDispatch(ctx, c) }()
	first, second := <-results, <-results
	if first != nil {
		first, second = second, first
	}
	if first != nil || !errors.Is(second, store.ErrStaleRevision) {
		t.Fatal(first, second)
	}
	if countRows(t, db, "select count(*) from native_charges")+countRows(t, db, "select count(*) from dispatch_charges") != 1 {
		t.Fatal("duplicate charge")
	}
}
