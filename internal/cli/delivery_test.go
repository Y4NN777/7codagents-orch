package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/delivery"
	"github.com/Y4NN777/7codagents-orch/internal/store/sqlite"
)

func TestWorkflowDelivery(t *testing.T) {
	db := dbPath(t)
	st, e := sqlite.Open(db)
	if e != nil {
		t.Fatal(e)
	}
	ctx := context.Background()
	contract := delivery.Digest([]byte("fixture"))
	if e = st.Schedule(ctx, "S", contract, 1); e != nil {
		t.Fatal(e)
	}
	m := delivery.Message{Version: 1, Channel: "team", Session: "S", State: "verified", Workflow: contract, Contract: contract, Report: contract}
	b, _ := json.Marshal(m)
	if _, e = st.Receive(ctx, "team", "S", b); e != nil {
		t.Fatal(e)
	}
	st.Close()
	code, env := runDB(t, db, "workflow", "inbox", "--channel", "team", "--session", "S")
	if code != 0 || resultMap(t, env)["report_digest"] != contract {
		t.Fatal(code, env.Error)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "channel.json")
	c := delivery.Config{Version: 1, Channel: "team", Sessions: []string{"S"}, Contract: contract, CA: "/absent", Cert: "/absent", Key: "/absent", Endpoint: "https://127.0.0.1:1", Peer: contract, Expires: time.Now().Add(time.Hour)}
	save := func() {
		b, _ := json.Marshal(c)
		if e := os.WriteFile(path, b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	save()
	call := func(want int) {
		code, env := runDB(t, db, "workflow", "deliver", "--channel", path)
		if code != want {
			t.Fatal(code, env.Error)
		}
	}
	call(ExitBlocked)
	ready := func(want int) Envelope {
		t.Helper()
		code, env := runDB(t, db, "workflow", "deliver", "--channel", path, "--ready")
		if code != want {
			t.Fatal(code, env.Error)
		}
		return env
	}
	pending := resultMap(t, ready(0))
	if ids, ok := pending["pending"].([]any); !ok || len(ids) != 1 || ids[0] != "S" || len(pending["receipts"].(map[string]any)) != 0 {
		t.Fatal(pending)
	}
	if code, _ := runDB(t, db, "workflow", "deliver", "--channel", path, "--follow", "--ready"); code != ExitUsage {
		t.Fatal(code)
	}
	c.Mode = "observe"
	save()
	ready(ExitBlocked)
	c.Mode = ""
	c.Contract = delivery.Digest([]byte("different"))
	save()
	call(ExitBlocked)
	c.Contract = contract
	save()
	if code, e := runDB(t, db, "workflow", "cancel", "--session", "S"); code != 0 {
		t.Fatal(code, e.Error)
	}
	call(0)
	settled := resultMap(t, ready(0))
	if len(settled["pending"].([]any)) != 0 || settled["receipts"].(map[string]any)["S"] != "cancelled" {
		t.Fatal(settled)
	}
	c.Mode = "supervise"
	save()
	call(ExitBlocked)
}
