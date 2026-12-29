package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/Y4NN777/7codagents-orch/internal/host"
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

func TestAdaptiveLaunch(t *testing.T) {
	db := dbPath(t)
	readyCLI(t, db, "M")
	file := filepath.Join(t.TempDir(), "note")
	if err := os.WriteFile(file, []byte("private-test-string"), 0600); err != nil {
		t.Fatal(err)
	}
	if code, e := runDB(t, db, "knowledge", "put", "--scope", "project", "--id", "N", "--mission", "M", "--expect", "0", "--file", file); code != 0 {
		t.Fatal(e)
	}
	code, e := runDB(t, db, "mission", "context", "--id", "M", "--scope", "project", "--query", "private-test", "--format", "auto")
	if code != 0 {
		t.Fatal(e)
	}
	preview := resultMap(t, e)
	app := newTestApp(&bytes.Buffer{}, &bytes.Buffer{})
	app.DBPath = db
	count := 0
	app.Codex = scriptedHost{name: "codex", events: func(spec host.LaunchSpec) []host.Event {
		count++
		if spec.Prompt != preview["text"] {
			t.Fatal("wrong prompt")
		}
		return []host.Event{
			scriptEvent(spec, 1, "one", "run.started", map[string]any{"session_id": "session"}),
			scriptEvent(spec, 2, "two", "run.terminated", map[string]any{"outcome": "exited", "exit_code": 0, "session_id": "session"}),
		}
	}}
	args := []string{"mission", "run", "--id", "M", "--host", "codex", "--source", newSource(t), "--workspace", filepath.Join(t.TempDir(), "ws"), "--timeout", "15s", "--native-opt-in", "--context-scope", "project", "--context-query", "private-test", "--context-digest"}
	if c, env := runApp(t, app, append(args, "wrong")...); c != ExitBlocked || count != 0 {
		t.Fatal(c, env.Error)
	}
	if c, env := runApp(t, app, append(args, preview["digest"].(string))...); c != 0 || count != 1 {
		t.Fatal(c, env.Error)
	}
	_, events := runDB(t, db, "mission", "events", "--id", "M")
	b, _ := json.Marshal(events)
	if !bytes.Contains(b, []byte(preview["digest"].(string))) || bytes.Contains(b, []byte("private-test-string")) {
		t.Fatal("missing manifest or exposed text")
	}
}
