package cli

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestAdaptiveCLI(t *testing.T) {
	db := dbPath(t)
	call := func(args ...string) map[string]any {
		t.Helper()
		code, e := runDB(t, db, args...)
		if code != 0 {
			t.Fatal(args, code, e.Error)
		}
		return resultMap(t, e)
	}
	call("mission", "create", "--id", "M", "--goal", "inspect", "--criterion", "tests pass", "--constraint", "no network")
	file := filepath.Join(t.TempDir(), "note")
	if err := os.WriteFile(file, []byte("data, with \"quotes\"\ntext"), 0600); err != nil {
		t.Fatal(err)
	}
	call("knowledge", "put", "--scope", "project", "--id", "N", "--mission", "M", "--expect", "0", "--file", file)
	var canonical string
	args := []string{"mission", "context", "--id", "M", "--scope", "project", "--query", "data", "--require-note", "N", "--format"}
	for _, f := range []string{"json", "toon", "markdown", "auto"} {
		r := call(append(args, f)...)
		if canonical == "" {
			canonical = r["canonical_digest"].(string)
		}
		text := r["text"].(string)
		if r["canonical_digest"] != canonical || r["digest"] != fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(text))) || len(r["sources"].([]any)) != 1 {
			t.Fatal(r)
		}
	}
	call("knowledge", "delete", "--scope", "project", "--id", "N", "--expect", "1")
	if code, _ := runDB(t, db, append(args, "auto")...); code != ExitBlocked {
		t.Fatal(code)
	}
}
