package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestKnowledge(t *testing.T) {
	db := dbPath(t)
	call := func(args ...string) map[string]any {
		t.Helper()
		code, e := runDB(t, db, args...)
		if code != 0 {
			t.Fatal(args, e.Error)
		}
		return resultMap(t, e)
	}
	call("mission", "create", "--id", "M", "--goal", "diagnose", "--criterion", "works", "--constraint", "no network")
	path := filepath.Join(t.TempDir(), "note")
	if err := os.WriteFile(path, []byte("Route cache cleared"), 0600); err != nil {
		t.Fatal(err)
	}
	n := call("knowledge", "put", "--scope", "private", "--id", "N", "--mission", "M", "--expect", "0", "--file", path)
	search := func(want int) {
		t.Helper()
		if got := call("knowledge", "search", "--scope", "shared", "--query", "cache ROUTE")["notes"].([]any); len(got) != want {
			t.Fatal(got)
		}
	}
	search(0)
	call("knowledge", "share", "--scope", "private", "--id", "N", "--expect", "1", "--approve", n["digest"].(string))
	search(1)
	call("knowledge", "delete", "--scope", "private", "--id", "N", "--expect", "1")
	search(0)
	if code, _ := runDB(t, db, "knowledge", "search"); code != ExitUsage {
		t.Fatal(code)
	}
}
