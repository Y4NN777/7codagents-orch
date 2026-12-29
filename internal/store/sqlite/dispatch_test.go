package sqlite

import (
	"context"
	"errors"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"sync"
	"sync/atomic"
	"testing"
)

func TestDispatch(t *testing.T) {
	db, path := openTemp(t)
	ctx := context.Background()
	var wins atomic.Int32
	var group sync.WaitGroup
	for i := 0; i < 5; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			if err := db.Reserve(ctx, "S", "contract"); err == nil {
				wins.Add(1)
			} else if !errors.Is(err, store.ErrStaleRevision) {
				t.Error(err)
			}
		}()
	}
	group.Wait()
	if wins.Load() != 1 {
		t.Fatal(wins.Load())
	}
	other, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if err := other.Reserve(ctx, "S", "contract"); err == nil {
		t.Fatal("replay after reopen")
	}
	if err := other.FinishDispatch(ctx, "S", "wrong", true); err == nil {
		t.Fatal("wrong fingerprint")
	}
	if err := db.FinishDispatch(ctx, "S", "contract", true); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishDispatch(ctx, "S", "contract", false); err == nil {
		t.Fatal("changed completion")
	}
	d, err := other.Dispatch(ctx, "S")
	if err != nil || d.State != "verified" {
		t.Fatal(d, err)
	}
}
