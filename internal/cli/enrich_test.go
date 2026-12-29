package cli

import (
	"bytes"
	"encoding/json"
	"github.com/Y4NN777/7codagents-orch/internal/host"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnrichedContext(t *testing.T) {
	db := dbPath(t)
	readyCLI(t, db, "M")
	root := t.TempDir()
	for name, text := range map[string]string{"engineer.md": "Concise", "project.md": "Regions", "go.mod": "module demo\n", "main.go": "package main\nfunc Dispatch(){}", "skills/routing/SKILL.md": "---\nname: routing\ndescription: routing\n---\nCheck regions\n"} {
		file := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"mission", "context", "--id", "M", "--scope", "project", "--query", "routing", "--format", "auto", "--profiles", root, "--skills", filepath.Join(root, "skills"), "--graph-root", root, "--package", ".", "--model", "gpt-5.6-luna", "--window", "1024", "--reserve", "100", "--used", "50"}
	code, e := runDB(t, db, args...)
	if code != 0 {
		t.Fatal(code, e.Error)
	}
	m := resultMap(t, e)
	if len(m["inputs"].(map[string]any)) != 4 || m["token_limit"] != float64(874) || !strings.Contains(m["text"].(string), "Dispatch") {
		t.Fatal(m)
	}
	if code, _ := runDB(t, db, append(args, "--used", "920")...); code != ExitBlocked {
		t.Fatal(code)
	}

	app := newTestApp(&bytes.Buffer{}, &bytes.Buffer{})
	app.DBPath = db
	calls := 0
	app.Codex = scriptedHost{name: "codex", events: func(spec host.LaunchSpec) []host.Event {
		calls++
		if spec.Prompt != m["text"] {
			t.Fatal("different message")
		}
		return []host.Event{
			scriptEvent(spec, 1, "one", "run.started", map[string]any{"session_id": "session"}),
			scriptEvent(spec, 2, "two", "run.terminated", map[string]any{"outcome": "exited", "exit_code": 0, "session_id": "session"}),
		}
	}}
	launch := []string{"mission", "run", "--id", "M", "--host", "codex", "--source", newSource(t), "--workspace", filepath.Join(t.TempDir(), "ws"), "--timeout", "15s", "--native-opt-in", "--context-digest", m["digest"].(string)}
	for i := 4; i < len(args); i += 2 {
		launch = append(launch, "--context-"+strings.TrimPrefix(args[i], "--"), args[i+1])
	}
	mod := filepath.Join(root, "go.mod")
	if err := os.WriteFile(mod, []byte("module demo\nrequire private.invalid/route v1.0.1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if c, _ := runApp(t, app, launch...); c != ExitBlocked || calls != 0 {
		t.Fatalf("changed module metadata admitted with stale digest: code %d, calls %d", c, calls)
	}
	if c, refreshed := runDB(t, db, args...); c != 0 || strings.Contains(resultMap(t, refreshed)["text"].(string), "private.invalid") || resultMap(t, refreshed)["digest"] == m["digest"] {
		t.Fatal("expected a new digest without raw module contents")
	}
	if err := os.WriteFile(mod, []byte("module demo\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{"Changed", "Regions"} {
		if err := os.WriteFile(filepath.Join(root, "project.md"), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		c, env := runApp(t, app, launch...)
		if body == "Changed" && (c != ExitBlocked || calls != 0) || body == "Regions" && (c != 0 || calls != 1) {
			t.Fatal(c, calls, env.Error)
		}
	}
	_, events := runDB(t, db, "mission", "events", "--id", "M")
	raw, _ := json.Marshal(events)
	if !bytes.Contains(raw, []byte("go-graph")) || !bytes.Contains(raw, []byte("o200k_base")) || bytes.Contains(raw, []byte("Concise")) || bytes.Contains(raw, []byte("Check regions")) {
		t.Fatal("manifest provenance or privacy")
	}
}
