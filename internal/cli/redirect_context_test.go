package cli

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/Y4NN777/7codagents-orch/internal/host"
)

type redirectCodex struct {
	resumeStub
	loaded bool
}

func (s *redirectCodex) TakeRollout() ([]byte, error) { return []byte("private rollout"), nil }
func (s *redirectCodex) LoadRollout(data []byte) error {
	s.loaded = string(data) == "private rollout"
	if !s.loaded {
		return host.ErrInvalidSpec
	}
	return nil
}
func (s *redirectCodex) Resume(r host.ResumeSpec) (host.RunHandle, <-chan host.Event, error) {
	if !s.loaded || r.NativeSessionID != "thread" || r.Model != "gpt-5.6-luna" || r.MaxCostNUSD != 0 {
		return host.RunHandle{}, nil, host.ErrInvalidSpec
	}
	*s.resumed++
	return s.Start(host.LaunchSpec{Prompt: r.Prompt, RegisterProcess: r.RegisterProcess, MissionID: r.MissionID, RunID: r.RunID, Attempt: r.Attempt, Workspace: r.Workspace})
}

func TestCodexCompiledRedirect(t *testing.T) {
	for _, format := range []string{"json", "markdown", "toon"} {
		t.Run(format, func(t *testing.T) {
			db := dbPath(t)
			readyCLI(t, db, "M")
			key := filepath.Join(t.TempDir(), "key")
			if err := os.WriteFile(key, make([]byte, 32), 0600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("ORCH_RESTART_KEY", key)
			dir := t.TempDir()
			if err := os.Chmod(dir, 0700); err != nil {
				t.Fatal(err)
			}
			ws := filepath.Join(t.TempDir(), "work")
			expected := "initial"
			calls, resumes := 0, 0
			stub := resumeStub{scriptedHost{name: "codex", events: func(s host.LaunchSpec) []host.Event {
				calls++
				if s.Prompt != expected {
					t.Fatal("changed context")
				}
				return []host.Event{scriptEvent(s, 1, "a", "run.started", nil), scriptEvent(s, 2, "b", "run.result", map[string]any{"usage": map[string]any{"input_tokens": 100, "cached_input_tokens": 50, "output_tokens": 10}}), scriptEvent(s, 3, "c", "run.terminated", map[string]any{"outcome": "exited", "result": "success", "session_id": "thread", "exit_code": 0})}
			}}, &resumes}
			run := func(want int, args ...string) {
				t.Helper()
				app := newTestApp(&bytes.Buffer{}, &bytes.Buffer{})
				app.DBPath = db
				app.Codex = &redirectCodex{resumeStub: stub}
				base := []string{"mission", "run", "--id", "M", "--workspace", ws, "--native-opt-in", "--host", "codex", "--timeout", "30s", "--checkpoint-dir", dir, "--native-model", "gpt-5.6-luna", "--budget-nusd", "200000000", "--reserve-nusd", "100000000"}
				if code, e := runApp(t, app, append(base, args...)...); code != want {
					t.Fatal(code, e.Error)
				}
			}
			run(0, "--source", newSource(t), "--prompt", expected)
			code, e := runDB(t, db, "mission", "context", "--id", "M", "--scope", "project", "--query", "second", "--format", format)
			if code != 0 {
				t.Fatal(e.Error)
			}
			r := resultMap(t, e)
			expected = r["text"].(string)
			digest := r["digest"].(string)
			code, e = runDB(t, db, "mission", "redirect", "--id", "M", "--run", "M-run-1", "--context-digest", digest)
			if code != 0 {
				t.Fatal(e.Error)
			}
			id := fmt.Sprint(resultMap(t, e)["id"])
			file := filepath.Join(t.TempDir(), "copy")
			if err := os.WriteFile(file, []byte(expected), 0600); err != nil {
				t.Fatal(err)
			}
			run(ExitBlocked, "--resume-from", "M-run-1", "--redirect", id, "--prompt-file", file)
			run(0, "--resume-from", "M-run-1", "--redirect", id, "--context-digest", digest, "--context-scope", "project", "--context-query", "second", "--context-format", format)
			if calls != 2 || resumes != 1 {
				t.Fatal(calls, resumes)
			}
		})
	}
}
