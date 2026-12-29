package sqlite

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Y4NN777/7codagents-orch/internal/store"
)

func TestNativeRedirect(t *testing.T) {
	ctx := context.Background()
	db, path := openTemp(t)
	readyMission(t, db, "M")
	spec := store.NativeReservation{Operation: "one", Assignment: "edit", Model: "model", Limit: 100, Reserve: 60}
	input := store.HostWorkspace{Root: "/work", Digest: "before", Native: &spec}
	_, a, _, err := db.BeginHostRun(ctx, "M", 2, input, nil, "codex", at)
	if err != nil {
		t.Fatal(err)
	}
	digest := "sha256:" + strings.Repeat("b", 64)
	if _, err = db.QueueRedirect(ctx, "M", "wrong", digest); err == nil {
		t.Fatal("wrong target")
	}
	other, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	results := make(chan error, 2)
	for _, conn := range []*DB{db, other} {
		go func() { _, e := conn.QueueRedirect(ctx, "M", a.RunID, digest); results <- e }()
	}
	first, second := <-results, <-results
	if (first == nil) == (second == nil) {
		t.Fatal(first, second)
	}
	if err = db.RecordNativeSession(ctx, "M", a.RunID, "native"); err != nil {
		t.Fatal(err)
	}
	cost := int64(50)
	_, _, _, err = db.FinishRun(ctx, "M", a.RunID, store.RunResult{Outcome: store.RunExited, Native: &store.NativeResult{Cost: &cost, Artifact: "after"}}, at)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	history, err := db.Redirects(ctx, "M")
	if err != nil || len(history) != 1 || history[0].State != "pending" {
		t.Fatal(history, err)
	}
	id := history[0].ID
	if _, err = db.Verify(ctx, "M", 4); !errors.Is(err, store.ErrRedirect) {
		t.Fatal("verification", err)
	}
	if _, _, _, err = db.BeginRun(ctx, "M", 4, "/else", []string{"true"}, at); !errors.Is(err, store.ErrRedirect) {
		t.Fatal("local bypass", err)
	}
	spec.Generation = 1
	spec.Operation = "two"
	spec.Session = "native"
	input.Digest = "after"
	spec.Reserve = 50
	start := func() error { _, _, _, e := db.BeginHostRun(ctx, "M", 4, input, nil, "codex", at); return e }
	if err = start(); !errors.Is(err, store.ErrRedirect) {
		t.Fatal("missing", err)
	}
	spec.RedirectID = id
	spec.PromptDigest = "sha256:" + strings.Repeat("a", 64)
	if err = start(); !errors.Is(err, store.ErrRedirect) {
		t.Fatal("changed", err)
	}
	spec.PromptDigest = digest
	if err = db.WithdrawRedirect(ctx, "M", id); err != nil {
		t.Fatal(err)
	}
	if err = start(); !errors.Is(err, store.ErrRedirect) {
		t.Fatal("withdrawn", err)
	}
	next, err := db.QueueRedirect(ctx, "M", a.RunID, digest)
	if err != nil || next.ID == id {
		t.Fatal(next, err)
	}
	if err = start(); !errors.Is(err, store.ErrRedirect) {
		t.Fatal("stale id", err)
	}
	spec.RedirectID = next.ID
	spec.Reserve = 51
	if err = start(); !errors.Is(err, store.ErrBudget) {
		t.Fatal("over budget", err)
	}
	spec.Reserve = 50
	if err = start(); err != nil {
		t.Fatal(err)
	}
	if err = db.WithdrawRedirect(ctx, "M", next.ID); err == nil {
		t.Fatal("late withdrawal")
	}
	if _, err = db.QueueRedirect(ctx, "M", a.RunID, digest); err == nil {
		t.Fatal("late redirect")
	}
	history, err = db.Redirects(ctx, "M")
	if err != nil || len(history) != 2 || history[0].State != "withdrawn" || history[1].State != "admitted" || history[1].AdmittedRun != "M-run-2" {
		t.Fatal(history, err)
	}
	events, err := db.Events(ctx, "M", 0)
	if err != nil {
		t.Fatal(err)
	}
	last := events[len(events)-1]
	if last.Type != "run.started" || last.Payload["redirect_digest"] != digest || last.Payload["redirect_id"] != float64(next.ID) {
		t.Fatal(last)
	}
	turns, err := db.NativeTurns(ctx, "M")
	if err != nil || len(turns) != 2 || turns[1].Reserve != 50 {
		t.Fatal(turns, err)
	}
}

func TestRemoteRedirectReplay(t *testing.T) {
	ctx := context.Background()
	db, path := openTemp(t)
	readyMission(t, db, "M")
	spec := store.NativeReservation{Operation: "original", Assignment: "edit", Model: "model", Limit: 100, Reserve: 60}
	_, a, _, err := db.BeginHostRun(ctx, "M", 2, store.HostWorkspace{Root: "/work", Digest: "before", Native: &spec}, nil, "codex", at)
	if err != nil {
		t.Fatal(err)
	}
	other, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	p := store.RedirectPlan{Mission: "M", Run: a.RunID, Operation: "original", Digest: "sha256:" + strings.Repeat("b", 64)}
	bad := p
	bad.Operation = "other"
	if _, err = db.ApplyRedirect(ctx, bad); !errors.Is(err, store.ErrRedirect) {
		t.Fatal(err)
	}
	replies := make(chan store.Redirect, 2)
	for _, conn := range []*DB{db, other} {
		go func() {
			r, e := conn.ApplyRedirect(ctx, p)
			if e != nil {
				t.Error(e)
			}
			replies <- r
		}()
	}
	r, s := <-replies, <-replies
	if r.ID <= 0 || r != s {
		t.Fatal(r, s)
	}
	if err = db.WithdrawRedirect(ctx, "M", r.ID); err != nil {
		t.Fatal(err)
	}
	db.Close()
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	replay, err := db.ApplyRedirect(ctx, p)
	if err != nil || replay.ID != r.ID || replay.State != "withdrawn" {
		t.Fatal(replay, err)
	}
	bad = p
	bad.Digest = "context:" + p.Digest
	if _, err = db.ApplyRedirect(ctx, bad); !errors.Is(err, store.ErrRedirect) {
		t.Fatal("changed instruction", err)
	}
	bad.After = r.ID + 100
	if _, err = db.ApplyRedirect(ctx, bad); !errors.Is(err, store.ErrRedirect) {
		t.Fatal("future cursor", err)
	}
	bad.After = r.ID
	next, err := db.ApplyRedirect(ctx, bad)
	if err != nil || next.ID <= r.ID {
		t.Fatal(next, err)
	}
	replay, err = db.ApplyRedirect(ctx, p)
	if err != nil || replay.ID != r.ID || replay.State != "withdrawn" {
		t.Fatal(replay, err)
	}
}
