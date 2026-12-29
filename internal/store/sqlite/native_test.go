package sqlite

import (
	"context"
	"errors"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"testing"
)

func TestManagedBudget(t *testing.T) {
	ctx := context.Background()
	db, path := openTemp(t)
	readyMission(t, db, "M")
	spec := store.NativeReservation{Operation: "first", Assignment: "edit", Model: "model", Limit: 1000, Reserve: 700}
	input := store.HostWorkspace{Root: "/work", Digest: "before", Native: &spec}
	_, a, _, e := db.BeginHostRun(ctx, "M", 2, input, nil, "codex", at)
	if e != nil {
		t.Fatal(e)
	}
	if e = db.RecordNativeSession(ctx, "M", a.RunID, "native"); e != nil {
		t.Fatal(e)
	}
	cost := int64(450)
	_, _, _, e = db.FinishRun(ctx, "M", a.RunID, store.RunResult{Outcome: store.RunExited, Native: &store.NativeResult{Artifact: "after", Cost: &cost}}, at)
	if e != nil {
		t.Fatal(e)
	}
	db.Close()
	db, e = Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	spec.Operation = "second"
	spec.Generation = 1
	spec.Session = "native"
	input.Digest = "after"
	if _, _, _, e = db.BeginHostRun(ctx, "M", 4, input, nil, "codex", at); !errors.Is(e, store.ErrBudget) {
		t.Fatal("budget", e)
	}
	if _, _, _, e = db.BeginHostRun(ctx, "M", 4, store.HostWorkspace{Root: "/work"}, nil, "codex", at); e == nil {
		t.Fatal("bypass")
	}
	spec.Reserve = 550
	input.Digest = "drift"
	if _, _, _, e = db.BeginHostRun(ctx, "M", 4, input, nil, "codex", at); e == nil {
		t.Fatal("artifact drift")
	}
	input.Digest = "after"
	_, a, _, e = db.BeginHostRun(ctx, "M", 4, input, nil, "codex", at)
	if e != nil || a.Attempt != 2 {
		t.Fatal(a, e)
	}
	if e = db.RecordNativeSession(ctx, "M", a.RunID, "native"); e != nil {
		t.Fatal(e)
	}
	if _, _, _, e = db.FinishRun(ctx, "M", a.RunID, store.RunResult{Outcome: store.RunExited, Native: &store.NativeResult{Artifact: "done"}}, at); e != nil {
		t.Fatal(e)
	}
	turns, e := db.NativeTurns(ctx, "M")
	if e != nil || len(turns) != 2 || turns[1].Cost != nil || *turns[0].Cost != 450 {
		t.Fatal(turns, e)
	}
	spec.Generation++
	spec.Operation = "third"
	input.Digest = "done"
	spec.Reserve = 1
	if _, _, _, e = db.BeginHostRun(ctx, "M", 6, input, nil, "codex", at); !errors.Is(e, store.ErrBudget) {
		t.Fatal("unknown cost not held", e)
	}
}
