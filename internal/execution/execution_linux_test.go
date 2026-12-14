//go:build linux

package execution

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T, script string) Spec {
	t.Helper()
	base := t.TempDir()
	work := filepath.Join(base, "work")
	if err := os.Mkdir(work, 0o700); err != nil {
		t.Fatal(err)
	}
	return Spec{ID: "R-1", MissionID: "M-1", AssignmentID: "A-1", Workspace: work, StateDir: filepath.Join(base, "state"), Argv: []string{"/bin/bash", "-c", script}, Deadline: time.Now().Add(5 * time.Second), Grace: 50 * time.Millisecond, OutputLimit: 1024, AllowAdvisory: true}
}

func TestRunOrdersIntentAndCapturesExit(t *testing.T) {
	spec := fixture(t, "printf 'out'; printf 'err' >&2; exit 7")
	var states []string
	r, err := Run(context.Background(), spec, func(r Record) error {
		states = append(states, r.State)
		if r.State == "Intent" && r.Process.PID != 0 {
			t.Error("process launched before intent persisted")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(states, ",") != "Intent,Running,Finished" || r.ExitCode == nil || *r.ExitCode != 7 || r.Reason != "exit_failed" || !r.TerminationConfirmed {
		t.Fatalf("states=%v record=%+v", states, r)
	}
	for name, want := range map[string]string{"stdout.log": "out", "stderr.log": "err"} {
		got, err := os.ReadFile(filepath.Join(spec.StateDir, name))
		if err != nil || string(got) != want {
			t.Fatalf("%s = %s: %v", name, got, err)
		}
	}
}

func TestIntentFailurePreventsLaunch(t *testing.T) {
	spec := fixture(t, "touch launched")
	want := errors.New("durability failed")
	if _, err := Run(context.Background(), spec, func(Record) error { return want }); !errors.Is(err, want) {
		t.Fatalf("error: %v", err)
	}
	if _, err := os.Stat(filepath.Join(spec.Workspace, "launched")); !os.IsNotExist(err) {
		t.Fatalf("process executed: %v", err)
	}
}

func TestRunDeadlineCleansStubbornChild(t *testing.T) {
	spec := fixture(t, "trap '' TERM; bash -c 'trap \"\" TERM; while :; do sleep 1; done' & echo $! > child.pid; wait")
	spec.Deadline = time.Now().Add(150 * time.Millisecond)
	r, err := Run(context.Background(), spec, func(Record) error { return nil })
	if err != nil || r.Reason != "timeout" || !r.CancellationRequested || !r.TerminationConfirmed {
		t.Fatalf("record=%+v error=%v", r, err)
	}
	data, err := os.ReadFile(filepath.Join(spec.Workspace, "child.pid"))
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if err == nil {
		tail := string(data)[strings.LastIndex(string(data), ")")+2:]
		if !strings.HasPrefix(tail, "Z ") && !strings.HasPrefix(tail, "X ") {
			t.Fatalf("child still active: %s", data)
		}
	}
}

func TestRunCancellationOutputAndEnvironment(t *testing.T) {
	t.Run("context cancellation", func(t *testing.T) {
		spec := fixture(t, "sleep 10")
		ctx, cancel := context.WithCancel(context.Background())
		r, err := Run(ctx, spec, func(r Record) error {
			if r.State == "Running" {
				cancel()
			}
			return nil
		})
		if err != nil || r.Reason != "cancelled" || !r.TerminationConfirmed {
			t.Fatalf("record=%+v %v", r, err)
		}
	})
	t.Run("output bound", func(t *testing.T) {
		spec := fixture(t, "while :; do printf '1234567890'; done")
		r, err := Run(context.Background(), spec, func(Record) error { return nil })
		if err != nil || r.Reason != "output_limit" || !r.OutputTruncated || !r.TerminationConfirmed {
			t.Fatalf("record=%+v %v", r, err)
		}
		info, err := os.Stat(filepath.Join(spec.StateDir, "stdout.log"))
		if err != nil || info.Size() > spec.OutputLimit {
			t.Fatalf("log bound: %v %v", info, err)
		}
	})
	t.Run("minimal environment", func(t *testing.T) {
		t.Setenv("ORCH_FIXTURE_SECRET", "must-not-inherit")
		spec := fixture(t, "test -z \"${ORCH_FIXTURE_SECRET:-}\" && test -z \"${SSH_AUTH_SOCK:-}\"")
		r, err := Run(context.Background(), spec, func(Record) error { return nil })
		if err != nil || r.ExitCode == nil || *r.ExitCode != 0 {
			t.Fatalf("record=%+v %v", r, err)
		}
	})
}

func TestRunRefusesUnsupportedEnforcement(t *testing.T) {
	spec := fixture(t, "touch launched")
	spec.RequireIsolation = true
	if _, err := Run(context.Background(), spec, func(Record) error { t.Fatal("observed unsupported run"); return nil }); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("isolation: %v", err)
	}
	spec.RequireIsolation = false
	spec.AllowAdvisory = false
	if _, err := Run(context.Background(), spec, func(Record) error { return nil }); !errors.Is(err, ErrAdvisory) {
		t.Fatalf("consent: %v", err)
	}
}

func TestInspectRefusesReusedIdentityAndCancellationFile(t *testing.T) {
	spec := fixture(t, "sleep 10")
	spec.CancelFile = filepath.Join(t.TempDir(), "cancel")
	r, err := Run(context.Background(), spec, func(r Record) error {
		if r.State != "Running" {
			return nil
		}
		status, err := Inspect(r.Process)
		if err != nil || status != "live" {
			t.Fatalf("live inspect: %s %v", status, err)
		}
		stale := r.Process
		stale.StartTicks = "wrong"
		if err := Stop(context.Background(), stale, 0); !errors.Is(err, ErrUncertain) {
			t.Fatalf("stale stop: %v", err)
		}
		status, err = Inspect(r.Process)
		if err != nil || status != "live" {
			t.Fatalf("stale identity signalled process: %s %v", status, err)
		}
		return os.WriteFile(spec.CancelFile, []byte("requested\n"), 0o600)
	})
	if err != nil || r.Reason != "cancelled" || !r.TerminationConfirmed {
		t.Fatalf("result: %+v %v", r, err)
	}
	status, err := Inspect(r.Process)
	if err != nil || status != "gone" {
		t.Fatalf("terminated inspect: %s %v", status, err)
	}
}

func TestControllerLockAndRunningPersistenceFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "controller.lock")
	unlock, err := Lock(path)
	if err != nil {
		t.Fatal(err)
	}
	if duplicate, err := Lock(path); !errors.Is(err, ErrBusy) {
		if duplicate != nil {
			duplicate()
		}
		t.Fatalf("duplicate controller: %v", err)
	}
	unlock()
	unlock, err = Lock(path)
	if err != nil {
		t.Fatalf("released lock: %v", err)
	}
	unlock()
	spec := fixture(t, "sleep 10")
	want := errors.New("persist started failed")
	r, err := Run(context.Background(), spec, func(r Record) error {
		if r.State == "Running" {
			return want
		}
		return nil
	})
	if !errors.Is(err, want) || !r.TerminationConfirmed {
		t.Fatalf("record=%+v error=%v", r, err)
	}
	status, err := Inspect(r.Process)
	if err != nil || status != "gone" {
		t.Fatalf("failed persistence left worker: %s %v", status, err)
	}
}

func TestExpiredLaunchIntentNeverStartsProcess(t *testing.T) {
	spec := fixture(t, "touch launched")
	spec.Deadline = time.Now().Add(500 * time.Millisecond)
	started := false
	r, err := Run(context.Background(), spec, func(r Record) error {
		if r.State == "Intent" {
			time.Sleep(time.Until(spec.Deadline) + 10*time.Millisecond)
		}
		if r.State == "Running" {
			started = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if started {
		t.Fatal("process launched after its deadline expired during durable intent")
	}
	if r.Reason != "timeout" || !r.TerminationConfirmed {
		t.Fatalf("record=%+v", r)
	}
	if _, err := os.Stat(filepath.Join(spec.Workspace, "launched")); !os.IsNotExist(err) {
		t.Fatalf("expired launch executed: %v", err)
	}
}
