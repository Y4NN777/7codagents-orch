package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/store"
	"github.com/Y4NN777/7codagents-orch/internal/store/sqlite"
)

func TestMissionSettle(t *testing.T) {
	db := dbPath(t)
	readyCLI(t, db, "M")
	ctx := context.Background()
	st, err := sqlite.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	spec := store.NativeReservation{Operation: "private-operation", Assignment: "edit", Model: "model", Limit: 100, Reserve: 60}
	_, a, _, err := st.BeginHostRun(ctx, "M", 2, store.HostWorkspace{Root: "/private-workspace", Digest: "base", Native: &spec}, nil, "codex", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = st.FinishRun(ctx, "M", a.RunID, store.RunResult{Outcome: store.RunFailed, ExitCode: 1}, time.Now()); err != nil {
		t.Fatal(err)
	}
	st.Close()
	call := func(want int, args ...string) map[string]any {
		t.Helper()
		code, e := runDB(t, db, append([]string{"mission"}, args...)...)
		if code != want {
			t.Fatalf("%v got %d %+v", args, code, e.Error)
		}
		raw, _ := json.Marshal(e.Result)
		if bytes.Contains(raw, []byte("private-")) {
			t.Fatal("leaked private evidence or identity")
		}
		if code != 0 {
			return nil
		}
		return resultMap(t, e)
	}
	budget := call(0, "budget", "--id", "M", "--details")
	entry := budget["entries"].([]any)[0].(map[string]any)
	if entry["basis"] != "held" || entry["run_id"] != a.RunID {
		t.Fatal(entry)
	}
	receipt := filepath.Join(t.TempDir(), "invoice")
	if err := os.WriteFile(receipt, []byte("private-invoice-line"), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"settle", "--id", "M", "--run", a.RunID, "--binding", entry["binding"].(string), "--receipt", receipt}
	call(ExitUsage, args...)
	args = append(args, "--charged-nusd", "0")
	for i := 0; i < 2; i++ {
		b := call(0, args...)
		if b["held_nusd"] != float64(0) || b["remaining_nusd"] != float64(100) || b["entries"].([]any)[0].(map[string]any)["basis"] != "billed" {
			t.Fatal(b)
		}
	}
	if err := os.WriteFile(receipt, []byte("changed invoice"), 0600); err != nil {
		t.Fatal(err)
	}
	call(ExitInconsistent, args...)
}
