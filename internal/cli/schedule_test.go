package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestScheduleCLI(t *testing.T) {
	root := t.TempDir()
	db := dbPath(t)
	profile, spec := filepath.Join(root, "policy"), filepath.Join(root, "spec")
	write := func(path, text string) {
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(profile, fmt.Sprintf(`{"version":1,"workspace_root":%q,"timeout_seconds":5,"max_attempts":1,"rules":[{"actor":"controller","action":"invoke","resource":"contains","effect":"allow"}]}`, root))
	original := `{"version":1,"id":"W","input":"ok","steps":[{"tool":"contains","match":"ok"}]}`
	write(spec, original)
	call := func(want int, op, id string, extra ...string) Envelope {
		t.Helper()
		args := []string{"workflow", op, "--session", id}
		if op != "cancel" && op != "status" {
			args = append(args, "--profile", profile, "--spec", spec)
		}
		code, e := runDB(t, db, append(args, extra...)...)
		if code != want {
			t.Fatal(args, code, e.Error)
		}
		return e
	}
	call(0, "schedule", "later", "--at", time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
	call(ExitInconsistent, "run", "later")
	call(0, "cancel", "later")
	call(ExitInconsistent, "wait", "later")
	call(0, "schedule", "soon", "--at", "2025-01-01T00:00:00Z")
	write(spec, `{"version":1,"id":"W","input":"ok changed","steps":[{"tool":"contains","match":"ok"}]}`)
	call(ExitInconsistent, "wait", "soon")
	write(spec, original)
	call(0, "wait", "soon")
	call(ExitInconsistent, "wait", "soon")
	if resultMap(t, call(0, "status", "soon"))["state"] != "verified" {
		t.Fatal("status")
	}
}
