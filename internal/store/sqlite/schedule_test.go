package sqlite

import (
	"context"
	"testing"
	"time"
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
