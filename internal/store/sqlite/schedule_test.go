package sqlite

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/store"
)

func TestScheduledDispatch(t *testing.T) {
	db, path := openTemp(t)
	ctx := context.Background()
	future := time.Now().Add(time.Hour).Unix()
	if err := db.Schedule(ctx, "later", "first", future); err != nil {
		t.Fatal(err)
	}
	if err := db.Reserve(ctx, "later", "first"); err == nil {
		t.Fatal("too early")
	}
	if err := db.CancelDispatch(ctx, "later"); err != nil {
		t.Fatal(err)
	}
	if err := db.Schedule(ctx, "now", "exact", 1); err != nil {
		t.Fatal(err)
	}
	other, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if err := other.Reserve(ctx, "now", "changed"); err == nil {
		t.Fatal("drift")
	}
	if err := other.Reserve(ctx, "now", "exact"); err != nil {
		t.Fatal(err)
	}
	if err := db.Reserve(ctx, "now", "exact"); err == nil {
		t.Fatal("duplicate")
	}
	if err := db.CancelDispatch(ctx, "now"); err != nil {
		t.Fatal(err)
	}
	if err := other.FinishDispatch(ctx, "now", "exact", true); err == nil {
		t.Fatal("approval overtook cancellation")
	}
	for id, state := range map[string]string{"now": "stop_requested", "later": "cancelled"} {
		d, err := db.Dispatch(ctx, id)
		if err != nil || d.State != state || d.Due < 1 {
			t.Fatal(d, err)
		}
	}
}

func TestScheduleBudget(t *testing.T) {
	db, path := openTemp(t)
	ctx := context.Background()
	if _, err := db.ScheduleBudget(ctx, "daily", "contract", 1, 1, 4, 100, 60); err != nil {
		t.Fatal(err)
	}
	if err := db.CancelDispatch(ctx, "daily.1"); err != nil {
		t.Fatal(err)
	}
	if err := db.Reserve(ctx, "daily.2", "drift"); err == nil {
		t.Fatal("wrong contract")
	}
	other, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer other.Close()
	ch := make(chan error, 2)
	go func() { ch <- db.Reserve(ctx, "daily.2", "contract") }()
	go func() { ch <- other.Reserve(ctx, "daily.3", "contract") }()
	a, b := <-ch, <-ch
	if !(a == nil && errors.Is(b, store.ErrBudget) || b == nil && errors.Is(a, store.ErrBudget)) {
		t.Fatal(a, b)
	}
	var won string
	for _, id := range []string{"daily.2", "daily.3"} {
		d, e := other.Dispatch(ctx, id)
		if e != nil || d.Budget == nil || d.Budget.Held != 60 || d.Budget.Remaining != 40 || d.Budget.Series != "daily" {
			t.Fatal(d, e)
		}
		if d.State == "reserved" {
			won = id
		} else if d.State != "scheduled" {
			t.Fatal(d)
		}
	}
	if e := db.CancelDispatch(ctx, won); e != nil {
		t.Fatal(e)
	}
	if e := db.Reserve(ctx, "daily.4", "contract"); !errors.Is(e, store.ErrBudget) {
		t.Fatal("unknown spend released", e)
	}
	d, e := other.Dispatch(ctx, "daily.4")
	if e != nil || d.State != "scheduled" {
		t.Fatal(d, e)
	}
	if _, e := db.ScheduleBudget(ctx, "once", "c", 1, 0, 1, 50, 50); e != nil {
		t.Fatal(e)
	}
	if e := other.Reserve(ctx, "once", "c"); e != nil {
		t.Fatal(e)
	}
	if e := db.FinishDispatch(ctx, "once", "c", true); e != nil {
		t.Fatal(e)
	}
	d, e = db.Dispatch(ctx, "once")
	if e != nil || d.Budget.Remaining != 0 {
		t.Fatal(d, e)
	}
}
