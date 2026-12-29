package sqlite

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"testing"
)

func TestSettleDispatch(t *testing.T) {
	db, path := openTemp(t)
	ctx := context.Background()
	digest := func(s string) string { return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(s))) }
	contract := digest("job")
	if _, e := db.ScheduleBudget(ctx, "job", contract, 1, 1, 3, 100, 60); e != nil {
		t.Fatal(e)
	}
	if e := db.Reserve(ctx, "job.1", contract); e != nil {
		t.Fatal(e)
	}
	invoice := store.Charge{Session: "job.1", Contract: contract, Report: digest("{}"), Source: digest("line1"), Amount: 30}
	if db.SettleDispatch(ctx, invoice) == nil {
		t.Fatal("uncertain effect")
	}
	if e := db.PublishDispatch(ctx, "job.1", contract, true, []byte("{}")); e != nil {
		t.Fatal(e)
	}
	wrong := invoice
	wrong.Report = digest("wrong")
	if db.SettleDispatch(ctx, wrong) == nil {
		t.Fatal("wrong report")
	}
	if e := db.SettleDispatch(ctx, invoice); e != nil {
		t.Fatal(e)
	}
	other, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer other.Close()
	if e = other.SettleDispatch(ctx, invoice); e != nil {
		t.Fatal("duplicate", e)
	}
	invoice.Amount = 31
	if other.SettleDispatch(ctx, invoice) == nil {
		t.Fatal("replacement")
	}
	if e = other.Reserve(ctx, "job.2", contract); e != nil {
		t.Fatal(e)
	}
	d, e := db.Dispatch(ctx, "job.1")
	if e != nil || d.Budget.Held != 60 || d.Budget.Charged != 30 || d.Budget.Remaining != 10 || d.Charge == nil || d.Charge.Amount != 30 {
		t.Fatal(d, e)
	}
	if e = db.PublishDispatch(ctx, "job.2", contract, false, []byte("{}")); e != nil {
		t.Fatal(e)
	}
	invoice.Session = "job.2"
	invoice.Amount = 90
	if db.SettleDispatch(ctx, invoice) == nil {
		t.Fatal("reused receipt")
	}
	invoice.Source = digest("line2")
	if e = db.SettleDispatch(ctx, invoice); e != nil {
		t.Fatal(e)
	}
	d, e = other.Dispatch(ctx, "job.3")
	if e != nil || d.Budget.Charged != 120 || d.Budget.Held != 0 || d.Budget.Remaining != -20 {
		t.Fatal(d, e)
	}
	if e = other.Reserve(ctx, "job.3", contract); !errors.Is(e, store.ErrBudget) {
		t.Fatal(e)
	}
}
