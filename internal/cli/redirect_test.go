package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Y4NN777/7codagents-orch/internal/host"
)

func TestMissionRedirect(t *testing.T) {
	t.Run("local", func(t *testing.T) { testMissionRedirect(t, false) })
	t.Run("remote", func(t *testing.T) { testMissionRedirect(t, true) })
}
func testMissionRedirect(t *testing.T, remote bool) {
	db := dbPath(t)
	readyCLI(t, db, "M")
	src, ws := newSource(t), filepath.Join(t.TempDir(), "ws")
	key := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(key, make([]byte, 32), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ORCH_RESTART_KEY", key)
	d := t.TempDir()
	if err := os.Chmod(d, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "review")
	const text = "private updated direction\n"
	write := func(body string) {
		if err := os.WriteFile(file, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(text)
	var replay []string
	var id string
	calls, resumed := 0, 0
	redirect := func(extra ...string) map[string]any {
		t.Helper()
		code, env := runDB(t, db, append([]string{"mission", "redirect", "--id", "M"}, extra...)...)
		if code != 0 {
			t.Fatal(code, env.Error)
		}
		raw, _ := json.Marshal(env.Result)
		if bytes.Contains(raw, []byte("private updated")) || bytes.Contains(raw, []byte(file)) {
			t.Fatal("prompt exposed")
		}
		return resultMap(t, env)
	}
	adapter := resumeStub{scriptedHost{name: "claude-code", events: func(s host.LaunchSpec) []host.Event {
		calls++
		if calls == 1 {
			args := []string{"--run", s.RunID, "--prompt-file", file}
			if remote {
				preview := redirect(append(args, "--plan")...)
				if len(redirect("--history")["redirects"].([]any)) != 0 {
					t.Fatal("plan queued")
				}
				grant := redirectChannel(t, db, preview)
				args = append(args, "--remote", grant)
				write("altered")
				if code, _ := runDB(t, db, append([]string{"mission", "redirect", "--id", "M"}, args...)...); code != ExitBlocked {
					t.Fatal(code)
				}
				write(text)
				replay = args
				unused := filepath.Join(t.TempDir(), "operator.db")
				code, env := runDB(t, unused, append([]string{"mission", "redirect", "--id", "M"}, args...)...)
				if code != ExitBlocked || env.Error == nil || env.Error.Kind != "delivery_unconfirmed" {
					t.Fatal(code, env.Error)
				}
				if _, err := os.Stat(unused); !os.IsNotExist(err) {
					t.Fatal("local fallback", err)
				}
				if len(redirect("--history")["redirects"].([]any)) != 1 {
					t.Fatal("missing committed request")
				}
			}
			r := redirect(args...)
			if remote && redirect(args...)["id"] != r["id"] {
				t.Fatal("different receipt")
			}
			id = fmt.Sprint(r["id"])
			if r["state"] != "pending" {
				t.Fatal(r)
			}
		} else if s.Prompt != text {
			t.Fatal("wrong prompt")
		}
		if err := os.WriteFile(filepath.Join(s.Workspace, "result"), []byte("done"), 0600); err != nil {
			t.Fatal(err)
		}
		return []host.Event{scriptEvent(s, 1, "a", "run.started", nil), scriptEvent(s, 2, "b", "run.result", map[string]any{"total_cost_usd": 0.1}), scriptEvent(s, 3, "c", "run.terminated", map[string]any{"outcome": "exited", "result": "success", "session_id": "sess1", "exit_code": 0})}
	}}, &resumed}
	run := func(want int, extra ...string) {
		t.Helper()
		app := newTestApp(&bytes.Buffer{}, &bytes.Buffer{})
		app.DBPath = db
		app.Claude = adapter
		args := []string{"mission", "run", "--id", "M", "--workspace", ws, "--native-opt-in", "--host", "claude-code", "--timeout", "30s", "--checkpoint-dir", d, "--native-model", "haiku", "--budget-nusd", "200000000"}
		if code, env := runApp(t, app, append(args, extra...)...); code != want {
			t.Fatal(code, env.Error)
		}
	}
	run(0, "--source", src, "--reserve-nusd", "150000000", "--prompt", "initial")
	resume := []string{"--resume-from", "M-run-1", "--reserve-nusd", "100000000", "--prompt-file", file}
	run(ExitBlocked, resume...)
	resume = append(resume, "--redirect", id)
	write("altered")
	run(ExitBlocked, resume...)
	if calls != 1 || resumed != 0 {
		t.Fatal("unexpected launch")
	}
	write(text)
	run(0, resume...)
	if calls != 2 || resumed != 1 {
		t.Fatal(calls, resumed)
	}
	if remote {
		r := redirect(replay...)
		if r["state"] != "admitted" || r["admitted_run"] != "M-run-2" || fmt.Sprint(r["id"]) != id {
			t.Fatal(r)
		}
	}
	history := redirect("--history")["redirects"].([]any)
	if len(history) != 1 || history[0].(map[string]any)["admitted_run"] != "M-run-2" {
		t.Fatal(history)
	}
	r := redirect("--run", "M-run-2", "--prompt-file", file)
	redirect("--withdraw", fmt.Sprint(r["id"]))
	code, out, _ := runHuman(t, db, "mission", "redirect", "--id", "M", "--history")
	if code != 0 || !strings.Contains(out, "#"+id+"  M-run-1  admitted  M-run-2") || !strings.Contains(out, "M-run-2  withdrawn") || strings.Contains(out, "map[") {
		t.Fatal(code, out)
	}
	if code, env := runDB(t, db, "mission", "events", "--id", "M"); code != 0 {
		t.Fatal(code, env.Error)
	} else if raw, _ := json.Marshal(env.Result); bytes.Contains(raw, []byte("private updated")) {
		t.Fatal("event prompt exposed")
	}
}
