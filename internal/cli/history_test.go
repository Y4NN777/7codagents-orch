package cli

import (
	"context"
	"github.com/Y4NN777/7codagents-orch/internal/store/sqlite"
	"testing"
)

func TestDispatchHistory(t *testing.T) {
	db := dbPath(t)
	st, err := sqlite.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"W1", "W2"} {
		if err := st.Schedule(context.Background(), id, "digest", 1); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.CancelDispatch(context.Background(), "W1"); err != nil {
		t.Fatal(err)
	}
	st.Close()
	code, e := runDB(t, db, "workflow", "history", "--limit", "1")
	if code != 0 {
		t.Fatal(code, e.Error)
	}
	entries := resultMap(t, e)["sessions"].([]any)
	if len(entries) != 1 || entries[0].(map[string]any)["state"] != "cancelled" {
		t.Fatal(entries)
	}
	if code, _ := runDB(t, db, "workflow", "history", "--limit", "101"); code != ExitUsage {
		t.Fatal(code)
	}
}
