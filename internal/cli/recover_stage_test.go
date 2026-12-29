package cli

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/execution"
	"github.com/Y4NN777/7codagents-orch/internal/host"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"github.com/Y4NN777/7codagents-orch/internal/store/sqlite"
)

type crashAtFinish struct {
	store.Store
	after bool
}

func (s crashAtFinish) FinishRun(ctx context.Context, id, run string, r store.RunResult, now time.Time) (mission.Mission, store.Attempt, mission.Event, error) {
	if r.Outcome != store.RunExited || r.Native == nil || r.Native.Artifact == "" {
		os.Exit(10)
	}
	if s.after {
		if _, _, _, err := s.Store.FinishRun(ctx, id, run, r, now); err != nil {
			os.Exit(11)
		}
	}
	os.Exit(12)
	panic("exit")
}

type stagedAdapter struct{ resumeStub }

func (a stagedAdapter) Start(s host.LaunchSpec) (host.RunHandle, <-chan host.Event, error) {
	pid := os.Getpid()
	id, err := execution.ProcessIdentity(pid)
	if err != nil {
		return host.RunHandle{}, nil, err
	}
	if err := s.RegisterProcess(pid, id); err != nil {
		return host.RunHandle{}, nil, err
	}
	h, ch, err := a.scriptedHost.Start(s)
	h.PID, h.ProcessIdentity = pid, id
	return h, ch, err
}

type stagedCodex struct{ stagedAdapter }

func (stagedCodex) TakeRollout() ([]byte, error) { return []byte("fixture"), nil }

func TestRecoveryAcrossSQLiteFinish(t *testing.T) {
	if stage := os.Getenv("ORCH_STAGE_CRASH"); stage != "" {
		dir := os.Getenv("ORCH_STAGE_ROOT")
		name := os.Getenv("ORCH_STAGE_HOST")
		model, source := "haiku", "host.claude"
		result := map[string]any{"total_cost_usd": 0.1}
		if name == "codex" {
			model, source = "gpt-5.6-luna", "host.codex"
			result = map[string]any{"usage": map[string]any{"input_tokens": 100, "cached_input_tokens": 50, "output_tokens": 10}}
		}
		stub := stagedAdapter{resumeStub{scriptedHost: scriptedHost{name: name, events: func(s host.LaunchSpec) []host.Event {
			events := []host.Event{scriptEvent(s, 1, "start", "run.started", nil), scriptEvent(s, 2, "result", "run.result", result), scriptEvent(s, 3, "end", "run.terminated", map[string]any{"outcome": "exited", "result": "success", "exit_code": 0, "session_id": "session-one"})}
			for i := range events {
				events[i].Source = source
			}
			return events
		}}}}
		var adapter host.Host = stub
		if name == "codex" {
			adapter = stagedCodex{stub}
		}
		open := func() (store.Store, error) {
			st, err := sqlite.Open(os.Getenv("ORCH_STAGE_DB"))
			return crashAtFinish{st, stage == "after"}, err
		}
		a := newTestApp(&bytes.Buffer{}, &bytes.Buffer{})
		_, err := a.missionRunHost(open, adapter, name, "M", os.Getenv("ORCH_STAGE_SRC"), filepath.Join(dir, "ws"), "", "edit", "test", nil, 30*time.Second, "", "", &contextRequest{}, &durableRun{dir: filepath.Join(dir, "state"), model: model, limit: 300000000, reserve: 150000000})
		t.Fatal(err)
	}
	for _, stage := range []string{"before", "after"} {
		for _, name := range []string{"claude-code", "codex"} {
			t.Run(name+"/"+stage, func(t *testing.T) {
				db, dir := dbPath(t), t.TempDir()
				readyCLI(t, db, "M")
				key := filepath.Join(dir, "key")
				if err := os.WriteFile(key, make([]byte, 32), 0600); err != nil {
					t.Fatal(err)
				}
				t.Setenv("ORCH_RESTART_KEY", key)
				state := filepath.Join(dir, "state")
				if err := os.Mkdir(state, 0700); err != nil {
					t.Fatal(err)
				}
				child := exec.Command(os.Args[0], "-test.run=^TestRecoveryAcrossSQLiteFinish$")
				child.Env = append(os.Environ(), "ORCH_STAGE_HOST="+name, "ORCH_STAGE_CRASH="+stage, "ORCH_STAGE_ROOT="+dir, "ORCH_STAGE_DB="+db, "ORCH_STAGE_SRC="+newSource(t))
				if out, err := child.CombinedOutput(); err == nil || child.ProcessState.ExitCode() != 12 {
					t.Fatal(err, string(out))
				}
				reconcile := func(want int) {
					t.Helper()
					code, e := runDB(t, db, "mission", "reconcile", "--id", "M", "--attempt", "1", "--checkpoint-dir", state)
					if code == 0 && resultMap(t, e)["finished_attempt"] != (stage == "before") {
						t.Fatal("wrong settlement path")
					}
					if code != want {
						t.Fatalf("want %d got %d %+v", want, code, e.Error)
					}
				}
				changed := filepath.Join(dir, "ws", "foreign")
				if err := os.WriteFile(changed, []byte("edit"), 0600); err != nil {
					t.Fatal(err)
				}
				reconcile(ExitBlocked)
				if err := os.Remove(changed); err != nil {
					t.Fatal(err)
				}
				if code, _ := runDB(t, db, "mission", "reconcile", "--id", "M", "--attempt", "1", "--checkpoint-dir", state, "--force"); code != ExitUsage {
					t.Fatal(code)
				}
				reconcile(0)
				reconcile(ExitBlocked)
				_, shown := runDB(t, db, "mission", "show", "--id", "M")
				if resultMap(t, shown)["state"] != "Verifying" {
					t.Fatal(shown)
				}
				_, e := runDB(t, db, "mission", "budget", "--id", "M")
				b := resultMap(t, e)
				basis, want := "reported_nusd", float64(100000000)
				if name == "codex" {
					basis, want = "estimated_nusd", 23000
				}
				if b["held_nusd"] != float64(0) || b[basis] != want || b["turns"] != float64(1) {
					t.Fatal(b)
				}
				_, e = runDB(t, db, "mission", "events", "--id", "M")
				count := 0
				for _, v := range resultMap(t, e)["events"].([]any) {
					if v.(map[string]any)["type"] == "run.terminated" {
						count++
					}
				}
				if count != 1 {
					t.Fatal("terminal events", count)
				}
			})
		}
	}
}
