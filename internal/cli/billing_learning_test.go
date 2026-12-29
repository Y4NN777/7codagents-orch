package cli

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/Y4NN777/7codagents-orch/internal/host"
)

// The controller observes lower provisional prices for Markdown. Final
// invoices reverse that ranking. Never combine the two series.
func TestFinalBillingFormatChoice(t *testing.T) {
	db := dbPath(t)
	const model = "claude-haiku-4-5-20251001"
	call := func(args ...string) map[string]any {
		t.Helper()
		code, e := runDB(t, db, append([]string{"mission"}, args...)...)
		if code != 0 {
			t.Fatal(args, code, e.Error)
		}
		return resultMap(t, e)
	}
	script := "test -f done\n"
	key := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(key, make([]byte, 32), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ORCH_RESTART_KEY", key)
	for i, format := range []string{"markdown", "json", "json", "markdown"} {
		id := fmt.Sprintf("M%d", i)
		dir, src := t.TempDir(), newSource(t)
		if err := os.WriteFile(filepath.Join(src, "test.sh"), []byte(script), 0600); err != nil {
			t.Fatal(err)
		}
		state := filepath.Join(dir, "state")
		if err := os.Mkdir(state, 0700); err != nil {
			t.Fatal(err)
		}
		call("create", "--id", id, "--goal", "make marker", "--criterion", "C:write marker", "--constraint", fmt.Sprintf("check:C:%x:test.sh", sha256.Sum256([]byte(script))))
		call("transition", "--id", id, "--to", "Ready")
		preview := call("context", "--id", id, "--scope", "project", "--query", "marker", "--format", format, "--model", model, "--window", "64000")
		observed, billed := 0.01, 30000000
		if format == "json" {
			observed, billed = 0.03, 10000000
		}
		app := newTestApp(&bytes.Buffer{}, &bytes.Buffer{})
		app.DBPath = db
		app.Claude = resumeStub{scriptedHost: scriptedHost{name: "claude-code", events: func(s host.LaunchSpec) []host.Event {
			if s.Prompt != preview["text"] {
				t.Fatal("unexpected compiled prompt")
			}
			if err := os.WriteFile(filepath.Join(s.Workspace, "done"), []byte(id), 0600); err != nil {
				t.Fatal(err)
			}
			return []host.Event{scriptEvent(s, 1, "start", "run.started", nil), scriptEvent(s, 2, "result", "run.result", map[string]any{"total_cost_usd": observed}), scriptEvent(s, 3, "end", "run.terminated", map[string]any{"outcome": "exited", "result": "success", "session_id": "session-" + id, "exit_code": 0})}
		}}}
		code, e := runApp(t, app, "mission", "run", "--id", id, "--assignment", "release", "--source", src, "--workspace", filepath.Join(dir, "work"), "--host", "claude-code", "--native-opt-in", "--timeout", "30s", "--checkpoint-dir", state, "--native-model", model, "--budget-nusd", "200000000", "--reserve-nusd", "150000000", "--context-digest", preview["digest"].(string), "--context-format", format, "--context-query", "marker", "--context-scope", "project", "--context-model", model, "--context-window", "64000")
		if code != 0 {
			t.Fatal(code, e.Error)
		}
		call("verify", "--id", id, "--expect", "4")
		entry := call("budget", "--id", id, "--details")["entries"].([]any)[0].(map[string]any)
		line := filepath.Join(dir, "line")
		if err := os.WriteFile(line, []byte(id), 0600); err != nil {
			t.Fatal(err)
		}
		call("settle", "--id", id, "--run", entry["run_id"].(string), "--binding", entry["binding"].(string), "--charged-nusd", strconv.Itoa(billed), "--receipt", line)
	}
	readyCLI(t, db, "Next")
	for _, scope := range []string{"private", "shared"} {
		r := call("context", "--id", "Next", "--scope", scope, "--query", "marker", "--format", "auto", "--model", model, "--window", "64000", "--history", "sqlite:start", "--workload", "release", "--cost-basis", "billed-claude-code")
		if r["economy"] != nil {
			t.Errorf("%s learned from project-only evidence: %v", scope, r["economy"])
		}
	}
	for basis, want := range map[string]string{"reported": "markdown", "billed-claude-code": "json", "billed-codex": ""} {
		r := call("context", "--id", "Next", "--scope", "project", "--query", "marker", "--format", "auto", "--model", model, "--window", "64000", "--history", "sqlite:start", "--workload", "release", "--cost-basis", basis)
		if want == "" {
			if r["economy"] != nil {
				t.Fatal("cross-provider training")
			}
			continue
		}
		econ, ok := r["economy"].(map[string]any)
		if !ok || r["format"] != want || econ["basis"] != basis || econ["samples"] != float64(2) || econ["successes"] != float64(2) {
			t.Fatal(basis, r["format"], econ)
		}
	}
}
