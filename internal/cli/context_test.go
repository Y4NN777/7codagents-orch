package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMissionContext(t *testing.T) {
	db := dbPath(t)
	call := func(args ...string) string {
		t.Helper()
		code, e := runDB(t, db, args...)
		if code != 0 {
			t.Fatal(args, e.Error)
		}
		b, _ := json.Marshal(e.Result)
		return string(b)
	}
	for _, id := range []string{"M", "S"} {
		call("mission", "create", "--id", id, "--goal", "diagnose", "--criterion", "works", "--constraint", "no network")
	}
	path := filepath.Join(t.TempDir(), "note")
	for _, id := range []string{"A", "B", "C"} {
		scope, body := "project", "old answer"
		if id == "C" {
			scope, body = "private", "secret answer"
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		call("knowledge", "put", "--scope", scope, "--id", id, "--mission", "S", "--expect", "0", "--file", path)
	}
	get := func() string {
		return call("mission", "context", "--id", "M", "--query", "answer", "--scope", "project", "--max-bytes", "700")
	}
	if got := get(); len(got) > 700 || strings.Count(got, "old answer") != 1 || strings.Contains(got, "secret") || !strings.Contains(got, "no network") || !strings.Contains(got, "works") {
		t.Fatal(got)
	}
	call("mission", "transition", "--id", "S", "--to", "Ready", "--expect", "1")
	if got := get(); strings.Contains(got, "old answer") {
		t.Fatal(got)
	}
	if code, _ := runDB(t, db, "mission", "context", "--id", "M", "--scope", "project", "--query", "answer", "--max-bytes", "10"); code != ExitBlocked {
		t.Fatal(code)
	}
}
