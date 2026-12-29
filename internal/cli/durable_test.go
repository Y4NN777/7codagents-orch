package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Y4NN777/7codagents-orch/internal/host"
)

type resumeStub struct {
	scriptedHost
	resumed *int
}

func (s resumeStub) Probe() host.Capabilities {
	c := s.scriptedHost.Probe()
	c.Resume = host.Enforced
	return c
}
func (s resumeStub) RegistersBeforeExec() bool { return true }
func (s resumeStub) Start(spec host.LaunchSpec) (host.RunHandle, <-chan host.Event, error) {
	h, ch, err := s.scriptedHost.Start(spec)
	h.PID = 4100 + spec.Attempt
	h.ProcessIdentity = "test-boot:123"
	if spec.RegisterProcess == nil {
		return host.RunHandle{}, nil, host.ErrInvalidSpec
	}
	if e := spec.RegisterProcess(h.PID, h.ProcessIdentity); e != nil {
		return host.RunHandle{}, nil, e
	}
	return h, ch, err
}
func (s resumeStub) Resume(r host.ResumeSpec) (host.RunHandle, <-chan host.Event, error) {
	if r.NativeSessionID != "sess1" || r.Model != "haiku" || r.MaxCostNUSD != 100000000 {
		return host.RunHandle{}, nil, host.ErrInvalidSpec
	}
	*s.resumed++
	return s.Start(host.LaunchSpec{Prompt: r.Prompt, RegisterProcess: r.RegisterProcess, MissionID: r.MissionID, RunID: r.RunID, Attempt: r.Attempt, Workspace: r.Workspace})
}

func TestDurableNativeCLI(t *testing.T) {
	db := dbPath(t)
	readyCLI(t, db, "M")
	src, ws := newSource(t), filepath.Join(t.TempDir(), "ws")
	key := filepath.Join(t.TempDir(), "key")
	if e := os.WriteFile(key, make([]byte, 32), 0600); e != nil {
		t.Fatal(e)
	}
	t.Setenv("ORCH_RESTART_KEY", key)
	d := t.TempDir()
	os.Chmod(d, 0700)
	calls, resumed := 0, 0
	adapter := resumeStub{scriptedHost{name: "claude-code", events: func(s host.LaunchSpec) []host.Event {
		calls++
		if calls == 1 && (s.Model != "haiku" || s.MaxCostNUSD != 150000000) {
			t.Errorf("wrong managed arguments %q %d", s.Model, s.MaxCostNUSD)
		}
		if e := os.WriteFile(filepath.Join(s.Workspace, "result"), []byte("done"), 0600); e != nil {
			t.Fatal(e)
		}
		return []host.Event{scriptEvent(s, 1, "a", "run.started", nil), scriptEvent(s, 2, "b", "run.result", map[string]any{"total_cost_usd": 0.1}), scriptEvent(s, 3, "c", "run.terminated", map[string]any{"outcome": "exited", "result": "success", "session_id": "sess1", "exit_code": 0})}
	}}, &resumed}
	run := func(want int, more ...string) {
		t.Helper()
		a := newTestApp(&bytes.Buffer{}, &bytes.Buffer{})
		a.DBPath = db
		a.Claude = adapter
		args := []string{"mission", "run", "--id", "M", "--workspace", ws, "--native-opt-in", "--host", "claude-code", "--timeout", "30s", "--prompt", "test", "--checkpoint-dir", d, "--native-model", "haiku", "--budget-nusd", "200000000"}
		code, env := runApp(t, a, append(args, more...)...)
		if code != want {
			t.Fatalf("want %d got %d %+v", want, code, env)
		}
	}
	run(0, "--source", src, "--reserve-nusd", "150000000")
	run(ExitBlocked, "--resume-from", "M-run-1", "--reserve-nusd", "150000000")
	if e := os.WriteFile(filepath.Join(ws, "result"), []byte("changed"), 0600); e != nil {
		t.Fatal(e)
	}
	run(ExitBlocked, "--resume-from", "M-run-1", "--reserve-nusd", "100000000")
	if e := os.WriteFile(filepath.Join(ws, "result"), []byte("done"), 0600); e != nil {
		t.Fatal(e)
	}
	run(0, "--resume-from", "M-run-1", "--reserve-nusd", "100000000")
	run(ExitBlocked, "--resume-from", "M-run-1", "--reserve-nusd", "1")
	code, env := runDB(t, db, "mission", "budget", "--id", "M")
	if code != 0 || resultMap(t, env)["reported_nusd"] != float64(200000000) || resultMap(t, env)["remaining_nusd"] != float64(0) {
		t.Fatal(code, env)
	}
	code, env = runDB(t, db, "mission", "graph", "--id", "M", "--project", "P", "--from", "Session:M-run-1", "--depth", "1")
	raw, _ := json.Marshal(env.Result)
	if code != 0 || bytes.Contains(raw, []byte("sess1")) || !bytes.Contains(raw, []byte("Run:M-run-2")) || !bytes.Contains(raw, []byte("resumes")) {
		t.Fatal(code, string(raw))
	}
	code, env = runDB(t, db, "mission", "attempts", "--id", "M")
	if code != 0 {
		t.Fatal(env.Error)
	}
	attempts := resultMap(t, env)["attempts"].([]any)
	if len(attempts) != 2 {
		t.Fatal(len(attempts))
	}
	for _, v := range attempts {
		a := v.(map[string]any)
		if a["pid"] != 4100+a["attempt"].(float64) || a["pid_start"] != "test-boot:123" {
			t.Fatalf("missing worker identity on attempt %v", a["attempt"])
		}
	}
	if calls != 2 || resumed != 1 {
		t.Fatal(calls, resumed)
	}
}

func TestRejectControllerFilesInSource(t *testing.T) {
	src := t.TempDir()
	t.Setenv("ORCH_RESTART_KEY", filepath.Join(src, "key"))
	d := durableRun{dir: t.TempDir(), model: "haiku", limit: 100, reserve: 50}
	if d.validate("claude-code", src, "") == nil {
		t.Fatal("key could be materialized")
	}
}

func TestNativeCostBasis(t *testing.T) {
	payload := map[string]any{"total_cost_usd": 1.0, "usage": map[string]any{"input_tokens": 100.0, "cached_input_tokens": 50.0, "output_tokens": 10.0}}
	if n := nativeCost("codex", "gpt-5.6-luna", payload); n == nil || *n != 23000 {
		t.Fatal(n)
	}
	if n := nativeCost("codex", "other", payload); n != nil {
		t.Fatal("unknown price")
	}
	if n := nativeCost("claude-code", "haiku", payload); n == nil || *n != 1000000000 {
		t.Fatal(n)
	}
}

func TestSQLiteHistoryPreview(t *testing.T) {
	db := dbPath(t)
	readyCLI(t, db, "M")
	code, env := runDB(t, db, "mission", "context", "--id", "M", "--scope", "project", "--query", "abc", "--format", "auto", "--model", "gpt-5.6-luna", "--window", "64000", "--history", "sqlite:start", "--workload", "release", "--cost-basis", "estimated")
	if code != 0 {
		t.Fatal(code, env.Error)
	}
}

type rejectedLaunch struct {
	resumeStub
	registered bool
}

func (a rejectedLaunch) Start(s host.LaunchSpec) (host.RunHandle, <-chan host.Event, error) {
	if a.registered {
		if err := s.RegisterProcess(4321, "boot:10"); err != nil {
			return host.RunHandle{}, nil, err
		}
	}
	return host.RunHandle{}, nil, host.ErrInvalidSpec
}

func TestDeniedManagedStart(t *testing.T) {
	for _, registered := range []bool{false, true} {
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
		a := newTestApp(&bytes.Buffer{}, &bytes.Buffer{})
		a.DBPath = db
		a.Claude = rejectedLaunch{resumeStub{scriptedHost: scriptedHost{name: "claude-code"}}, registered}
		code, e := runApp(t, a, "mission", "run", "--id", "M", "--workspace", filepath.Join(dir, "workspace"), "--source", newSource(t), "--native-opt-in", "--host", "claude-code", "--timeout", "30s", "--prompt", "test", "--checkpoint-dir", state, "--native-model", "model", "--budget-nusd", "100", "--reserve-nusd", "60")
		if code != ExitFailed || e.Error == nil || e.Error.Kind != "host_failed" {
			t.Fatal(code, e.Error)
		}
		code, e = runDB(t, db, "mission", "budget", "--id", "M")
		held := float64(0)
		if registered {
			held = 60
		}
		if code != 0 || resultMap(t, e)["held_nusd"] != held {
			t.Fatalf("registered=%v budget=%v", registered, e.Result)
		}
	}
}
