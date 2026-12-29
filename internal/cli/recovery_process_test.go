package cli

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/execution"
	"github.com/Y4NN777/7codagents-orch/internal/host"
)

// The test owns the live worker. The child controller exits abruptly
// when it begins reading the injected adapter's first event.
type interruptedAdapter struct {
	resumeStub
	pid int
}

func (a interruptedAdapter) Start(spec host.LaunchSpec) (host.RunHandle, <-chan host.Event, error) {
	identity, err := execution.ProcessIdentity(a.pid)
	if err != nil {
		return host.RunHandle{}, nil, err
	}
	if os.Getenv("ORCH_TEST_CRASH_STAGE") == "before" {
		_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
	}
	if spec.RegisterProcess == nil {
		return host.RunHandle{}, nil, host.ErrInvalidSpec
	}
	if err := spec.RegisterProcess(a.pid, identity); err != nil {
		return host.RunHandle{}, nil, err
	}
	ch := make(chan host.Event)
	go func() {
		ch <- scriptEvent(spec, 1, "started", "run.started", nil)
		_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
	}()
	return host.RunHandle{RunID: spec.RunID, Attempt: spec.Attempt, Host: a.name, PID: a.pid, ProcessIdentity: identity}, ch, nil
}

func TestManagedControllerCrash(t *testing.T) {
	if raw := os.Getenv("ORCH_TEST_CONTROLLER_WORKER"); raw != "" {
		pid, err := strconv.Atoi(raw)
		if err != nil {
			t.Fatal(err)
		}
		a := newTestApp(&bytes.Buffer{}, &bytes.Buffer{})
		a.DBPath = os.Getenv("ORCH_TEST_DB")
		name := os.Getenv("ORCH_TEST_ADAPTER")
		adapter := interruptedAdapter{resumeStub: resumeStub{scriptedHost: scriptedHost{name: name}}, pid: pid}
		a.Claude = adapter
		a.Codex = adapter
		dir := os.Getenv("ORCH_TEST_PRIVATE")
		code, e := runApp(t, a, "mission", "run", "--id", "M", "--workspace", filepath.Join(dir, "workspace"), "--source", os.Getenv("ORCH_TEST_SOURCE"), "--native-opt-in", "--host", name, "--timeout", "30s", "--prompt", "test", "--checkpoint-dir", filepath.Join(dir, "state"), "--native-model", "model", "--budget-nusd", "200000000", "--reserve-nusd", "150000000")
		t.Fatal("controller returned unexpectedly", code, e.Error)
	}
	for _, name := range []string{"claude-code", "codex"} {
		for _, stage := range []string{"before", "after"} {
			t.Run(name+"/"+stage, func(t *testing.T) {
				db, dir := dbPath(t), t.TempDir()
				readyCLI(t, db, "M")
				if err := os.Mkdir(filepath.Join(dir, "state"), 0700); err != nil {
					t.Fatal(err)
				}
				key := filepath.Join(dir, "key")
				if err := os.WriteFile(key, make([]byte, 32), 0600); err != nil {
					t.Fatal(err)
				}
				worker := exec.Command("sleep", "90")
				if err := worker.Start(); err != nil {
					t.Fatal(err)
				}
				defer func() {
					if worker.ProcessState == nil {
						_ = worker.Process.Kill()
						_ = worker.Wait()
					}
				}()
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestManagedControllerCrash$")
				child.Env = append(os.Environ(), "ORCH_TEST_CRASH_STAGE="+stage, "ORCH_TEST_CONTROLLER_WORKER="+strconv.Itoa(worker.Process.Pid), "ORCH_TEST_DB="+db, "ORCH_TEST_ADAPTER="+name, "ORCH_TEST_PRIVATE="+dir, "ORCH_TEST_SOURCE="+newSource(t), "ORCH_RESTART_KEY="+key)
				out, err := child.CombinedOutput()
				if ctx.Err() != nil || err == nil || child.ProcessState == nil || child.ProcessState.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
					t.Fatalf("child %v %s", err, out)
				}
				reconcile := func(kind string) {
					t.Helper()
					_, e := runDB(t, db, "mission", "reconcile", "--id", "M", "--attempt", "1", "--force")
					if e.Error == nil || e.Error.Kind != kind {
						t.Fatalf("want %s got %+v", kind, e.Error)
					}
				}
				held := float64(150000000)
				if stage == "before" {
					held = 0
				} else {
					reconcile("attempt_alive")
				}
				if err := worker.Process.Kill(); err != nil {
					t.Fatal(err)
				}
				_ = worker.Wait()
				reconcile("attempt_lost")
				code, e := runDB(t, db, "mission", "budget", "--id", "M")
				if code != 0 {
					t.Fatal(e.Error)
				}
				b := resultMap(t, e)
				if b["turns"] != float64(1) || b["held_nusd"] != held || b["remaining_nusd"] != 200000000-held {
					t.Fatal(b)
				}
			})
		}
	}
}
