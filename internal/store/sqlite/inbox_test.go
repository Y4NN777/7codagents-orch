package sqlite

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Y4NN777/7codagents-orch/internal/store"
)

func TestInbox(t *testing.T) {
	db, path := openTemp(t)
	ctx := context.Background()
	var writes atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			fresh, e := db.Receive(ctx, "team", "S", []byte(`{"version":1}`))
			if e != nil {
				t.Error(e)
			} else if fresh {
				writes.Add(1)
			}
		}()
	}
	wg.Wait()
	if writes.Load() != 1 {
		t.Fatal(writes.Load())
	}
	other, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer other.Close()
	if _, e = other.Receive(ctx, "team", "S", []byte(`{"version":2}`)); !errors.Is(e, store.ErrStaleRevision) {
		t.Fatal(e)
	}
	if _, e = other.Inbox(ctx, "other", "S"); !errors.Is(e, store.ErrNotFound) {
		t.Fatal(e)
	}
	if got, e := other.Inbox(ctx, "team", "S"); e != nil || string(got) != `{"version":1}` {
		t.Fatal(string(got), e)
	}
}
