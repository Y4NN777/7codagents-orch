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

func TestNativeVerification(t *testing.T) {
	for _, name := range []string{"codex", "claude-code"} {
		t.Run(name, func(t *testing.T) {
			db := dbPath(t)
			src := newSource(t)
			ws := filepath.Join(t.TempDir(), "ws")
			script := []byte("set -eu\ntest \"$PWD\" = /artifact\ntest ! -e /etc/passwd\ntest \"$(cat result)\" = done\n")
			write := func(root, path string, b []byte) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(root, path), b, 0600); err != nil {
					t.Fatal(err)
				}
			}
			write(src, "check.sh", script)
			call := func(want int, args ...string) Envelope {
				t.Helper()
				code, env := runDB(t, db, append([]string{"mission"}, args...)...)
				if code != want {
					t.Fatalf("%v: got %d, want %d: %+v", args, code, want, env)
				}
				return env
			}
			call(0, "create", "--id", "M", "--goal", "produce result", "--criterion", "C:result is done", "--constraint", fmt.Sprintf("check:C:%x:check.sh", sha256.Sum256(script)))
			call(0, "transition", "--id", "M", "--to", "Ready")
			adapter := scriptedHost{name: name, events: func(spec host.LaunchSpec) []host.Event {
				write(spec.Workspace, "result", []byte("done"))
				write(spec.Workspace, "check.sh", []byte("exit 0"))
				return []host.Event{scriptEvent(spec, 1, "e1", "run.started", nil), scriptEvent(spec, 2, "e2", "run.terminated", map[string]any{"outcome": "exited", "exit_code": 0})}
			}}
			app := newTestApp(&bytes.Buffer{}, &bytes.Buffer{})
			app.DBPath = db
			if name == "codex" {
				app.Codex = adapter
			} else {
				app.Claude = adapter
			}
			code, env := runApp(t, app, "mission", "run", "--id", "M", "--source", src, "--workspace", ws, "--host", name, "--native-opt-in", "--timeout", "30s", "--prompt", "fixture")
			if code != 0 {
				t.Fatal(code, env)
			}
			blocked := call(ExitBlocked, "verify", "--id", "M", "--expect", "4")
			if blocked.Result == nil {
				t.Fatal("native attempt did not record the rejected script")
			}
			receipt := resultMap(t, blocked)
			if receipt["decision"] != "BLOCKED" || receipt["verifier"].(map[string]any)["identity"] != "orch/isolated-bash-v1" {
				t.Fatal(receipt)
			}
			call(ExitBlocked, "approve", "--id", "M", "--expect", "4", "--receipt", receipt["receipt_id"].(string))
			if os.Getenv("ORCH_VERIFY_ISOLATION") != "1" {
				return
			}
			write(ws, "check.sh", script)
			ready := resultMap(t, call(0, "verify", "--id", "M", "--expect", "4"))
			if ready["decision"] != "READY" || ready["artifact"].(map[string]any)["dirty"] != true {
				t.Fatal(ready)
			}
			approve := []string{"approve", "--id", "M", "--expect", "4", "--receipt", ready["receipt_id"].(string)}
			write(ws, "result", []byte("changed"))
			call(ExitBlocked, approve...)
			failed := resultMap(t, call(ExitBlocked, "verify", "--id", "M", "--expect", "4"))
			if failed["decision"] != "FAILED" {
				t.Fatal(failed)
			}
			write(ws, "result", []byte("done"))
			call(ExitBlocked, approve...)
			ready = resultMap(t, call(0, "verify", "--id", "M", "--expect", "4"))
			approve[len(approve)-1] = ready["receipt_id"].(string)
			if missionField(t, call(0, approve...))["state"] != "Succeeded" {
				t.Fatal("approval failed")
			}
		})
	}
}
