package cli

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/Y4NN777/7codagents-orch/internal/host"
)

func TestEconomyResumeSQLite(t *testing.T) {
	db := dbPath(t)
	key := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(key, make([]byte, 32), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ORCH_RESTART_KEY", key)
	call := func(args ...string) map[string]any {
		t.Helper()
		code, env := runDB(t, db, append([]string{"mission"}, args...)...)
		if code != 0 {
			t.Fatal(args, code, env.Error)
		}
		return resultMap(t, env)
	}
	preview := func(id, format string, extra ...string) map[string]any {
		return call(append([]string{"context", "--id", id, "--scope", "project", "--query", "marker", "--format", format, "--model", "haiku", "--tokenizer", "o200k_base", "--window", "64000"}, extra...)...)
	}
	for _, id := range []string{"First", "Second"} {
		dir, src := t.TempDir(), newSource(t)
		check := "test -f done\n"
		if err := os.WriteFile(filepath.Join(src, "test.sh"), []byte(check), 0600); err != nil {
			t.Fatal(err)
		}
		state := filepath.Join(dir, "state")
		if err := os.Mkdir(state, 0700); err != nil {
			t.Fatal(err)
		}
		call("create", "--id", id, "--goal", "create marker", "--criterion", "C:marker", "--constraint", fmt.Sprintf("check:C:%x:test.sh", sha256.Sum256([]byte(check))))
		call("transition", "--id", id, "--to", "Ready")
		resumed := 0
		for turn, format := range []string{"markdown", "json"} {
			r := preview(id, format)
			app := newTestApp(&bytes.Buffer{}, &bytes.Buffer{})
			app.DBPath = db
			app.Claude = resumeStub{scriptedHost{name: "claude-code", events: func(s host.LaunchSpec) []host.Event {
				if s.Prompt != r["text"] {
					t.Fatal("prompt drift")
				}
				if turn == 1 {
					if err := os.WriteFile(filepath.Join(s.Workspace, "done"), []byte(id), 0600); err != nil {
						t.Fatal(err)
					}
				}
				return []host.Event{scriptEvent(s, 1, "a", "run.started", nil), scriptEvent(s, 2, "b", "run.result", map[string]any{"total_cost_usd": 0.01}), scriptEvent(s, 3, "c", "run.terminated", map[string]any{"outcome": "exited", "result": "success", "session_id": "sess1", "exit_code": 0})}
			}}, &resumed}
			args := []string{"mission", "run", "--id", id, "--assignment", "release", "--workspace", filepath.Join(dir, "work"), "--native-opt-in", "--host", "claude-code", "--timeout", "30s", "--checkpoint-dir", state, "--native-model", "haiku", "--budget-nusd", "200000000", "--reserve-nusd", "100000000", "--context-digest", r["digest"].(string), "--context-query", "marker", "--context-scope", "project", "--context-format", format, "--context-model", "haiku", "--context-tokenizer", "o200k_base", "--context-window", "64000"}
			if turn == 0 {
				args = append(args, "--source", src)
			} else {
				args = append(args, "--resume-from", id+"-run-1")
			}
			if code, e := runApp(t, app, args...); code != 0 {
				t.Fatal(turn, code, e.Error)
			}
		}
		if resumed != 1 {
			t.Fatal(resumed)
		}
		call("verify", "--id", id, "--expect", "6")
	}
	readyCLI(t, db, "Next")
	for _, phase := range []string{"sqlite:start", "sqlite:resume"} {
		r := preview("Next", "auto", "--history", phase, "--workload", "release", "--cost-basis", "reported")
		if phase == "sqlite:start" {
			if r["economy"] != nil {
				t.Error("unverified starts influenced selection", r["economy"])
			}
			continue
		}
		econ, ok := r["economy"].(map[string]any)
		if !ok || econ["mode"] != "resend" || econ["samples"] != float64(2) || r["format"] != "json" {
			t.Error("wrong resume cohort", econ)
		}
	}
}
