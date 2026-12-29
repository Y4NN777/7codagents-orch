package sqlite

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/store"
)

func TestRemoteLease(t *testing.T) {
	ctx := context.Background()
	db, path := openTemp(t)
	other, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer other.Close()
	if _, e = db.ScheduleRemote(ctx, "job", "contract", 1, 1, 3, 100, 60); e != nil {
		t.Fatal(e)
	}
	if e = db.Reserve(ctx, "job.1", "contract"); e == nil {
		t.Fatal("local bypass")
	}
	a := store.Lease{Session: "job.1", Contract: "contract", Peer: "peer", Channel: "lab", Attempt: "first"}
	b := a
	b.Attempt = "other"
	until := time.Now().Unix() + 15
	done := make(chan error, 2)
	go func() { done <- db.Claim(ctx, a, until) }()
	go func() { done <- other.Claim(ctx, b, until) }()
	first, second := <-done, <-done
	if (first == nil) == (second == nil) {
		t.Fatal(first, second)
	}
	if e = db.Renew(ctx, a, until); e != nil {
		a, b = b, a
	}
	if e = other.Renew(ctx, a, until); e != nil {
		t.Fatal(e)
	}
	if e = db.Renew(ctx, b, until); e == nil {
		t.Fatal("other attempt")
	}
	if e = db.Claim(ctx, a, until); e == nil {
		t.Fatal("duplicate claim")
	}
	b = a
	b.Session = "job.2"
	if e = db.Claim(ctx, b, until); !errors.Is(e, store.ErrBudget) {
		t.Fatal(e)
	}
	d, e := other.Dispatch(ctx, b.Session)
	if e != nil || d.State != "scheduled" || d.Budget.Held != 60 || !d.Remote {
		t.Fatal(d, e)
	}
	if e = db.PublishDispatch(ctx, a.Session, a.Contract, true, []byte("{}")); e == nil {
		t.Fatal("local publish")
	}
	b = a
	b.Peer = "foreign"
	if e = db.ReportLease(ctx, b, []byte("{}")); e == nil {
		t.Fatal("wrong peer")
	}
	if _, e = db.db.Exec("UPDATE dispatch_leases SET expires=1"); e != nil {
		t.Fatal(e)
	}
	d, e = other.Dispatch(ctx, a.Session)
	if e != nil || d.State != "unknown" || d.Budget.Held != 60 {
		t.Fatal(d, e)
	}
	trace, err := other.DispatchTrace(ctx, a.Session)
	if err != nil || trace.State != "unknown" || len(trace.Events) != 2 || trace.Events[1].State != "leased" {
		t.Fatal(trace, err)
	}
	if db.Claim(ctx, a, until) == nil || db.Renew(ctx, a, until) == nil || db.ReportLease(ctx, a, []byte("{}")) == nil {
		t.Fatal("expired authority")
	}
}

func TestRemoteStopAndReport(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	if _, e := db.ScheduleRemote(ctx, "job", "contract", 1, 1, 2, 100, 50); e != nil {
		t.Fatal(e)
	}
	a := store.Lease{Session: "job.1", Contract: "contract", Peer: "peer", Channel: "lab", Attempt: "first"}
	until := time.Now().Unix() + 15
	if e := db.Claim(ctx, a, until); e != nil {
		t.Fatal(e)
	}
	if e := db.CancelDispatch(ctx, a.Session); e != nil {
		t.Fatal(e)
	}
	if db.Renew(ctx, a, until) == nil || db.ReportLease(ctx, a, []byte("{}")) == nil {
		t.Fatal("cancelled claim")
	}
	a.Session = "job.2"
	a.Attempt = "second"
	if e := db.Claim(ctx, a, until); e != nil {
		t.Fatal(e)
	}
	if e := db.ReportLease(ctx, a, []byte("{}")); e != nil {
		t.Fatal(e)
	}
	if e := db.ReportLease(ctx, a, []byte("{}")); e != nil {
		t.Fatal("lost acknowledgement", e)
	}
	if db.ReportLease(ctx, a, []byte(`{"changed":true}`)) == nil {
		t.Fatal("changed replay")
	}
	d, e := db.Dispatch(ctx, a.Session)
	if e != nil || d.State != "reported" || d.Budget.Held != 100 {
		t.Fatal(d, e)
	}
}
