package execution

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// waitGone polls until pid no longer exists or the deadline expires.
func waitGone(t *testing.T, pid int, within time.Duration) {
	t.Helper()
	deadline := time.Now().Add(within)
	for {
		err := syscall.Kill(pid, 0)
		if errors.Is(err, syscall.ESRCH) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("process %d still alive after %v (kill err=%v)", pid, within, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestRunTimeoutTerminates(t *testing.T) {
	spec := shSpec(t, `sleep 30`)
	spec.Timeout = 200 * time.Millisecond
	spec.GracePeriod = 200 * time.Millisecond
	start := time.Now()
	res, err := Run(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != TimedOut {
		t.Fatalf("outcome = %s", res.Outcome)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("timeout took %v", elapsed)
	}
	waitGone(t, res.PID, 2*time.Second)
}

func TestRunCancellationTerminates(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	time.AfterFunc(150*time.Millisecond, cancel)

	spec := shSpec(t, `sleep 30`)
	spec.GracePeriod = 200 * time.Millisecond
	res, err := Run(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != Cancelled {
		t.Fatalf("outcome = %s", res.Outcome)
	}
	waitGone(t, res.PID, 2*time.Second)
}

func TestRunTimeoutKillsProcessGroup(t *testing.T) {
	spec := shSpec(t, `sleep 30 & echo $! > child.pid; wait`)
	spec.Timeout = 200 * time.Millisecond
	spec.GracePeriod = 300 * time.Millisecond
	res, err := Run(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != TimedOut {
		t.Fatalf("outcome = %s", res.Outcome)
	}
	data, err := os.ReadFile(filepath.Join(spec.Dir, "child.pid"))
	if err != nil {
		t.Fatalf("child pid not recorded: %v", err)
	}
	child, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatalf("child pid %q: %v", data, err)
	}
	waitGone(t, child, 2*time.Second)
}

func TestRunKillsGroupStragglersAfterNormalExit(t *testing.T) {
	spec := shSpec(t, `sleep 30 & echo $! > child.pid; exit 0`)
	res, err := Run(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != Exited || res.ExitCode != 0 {
		t.Fatalf("outcome = %s, exit = %d", res.Outcome, res.ExitCode)
	}
	data, err := os.ReadFile(filepath.Join(spec.Dir, "child.pid"))
	if err != nil {
		t.Fatalf("child pid not recorded: %v", err)
	}
	child, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatalf("child pid %q: %v", data, err)
	}
	t.Cleanup(func() { _ = syscall.Kill(child, syscall.SIGKILL) })
	waitGone(t, child, 2*time.Second)
}

func TestRunGracefulTermination(t *testing.T) {
	spec := shSpec(t, `trap 'exit 0' TERM; while :; do sleep 0.02; done`)
	spec.Timeout = 250 * time.Millisecond
	spec.GracePeriod = 2 * time.Second
	res, err := Run(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != TimedOut {
		t.Fatalf("outcome = %s", res.Outcome)
	}
	if res.ExitCode != 0 {
		t.Fatalf("exit code = %d, signal = %d", res.ExitCode, res.Signal)
	}
	if res.Duration >= 1500*time.Millisecond {
		t.Fatalf("graceful stop took %v, grace was not honoured", res.Duration)
	}
}

func TestRunForcedKillAfterGrace(t *testing.T) {
	spec := shSpec(t, `trap '' TERM; while :; do sleep 0.02; done`)
	spec.Timeout = 200 * time.Millisecond
	spec.GracePeriod = 200 * time.Millisecond
	res, err := Run(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != TimedOut {
		t.Fatalf("outcome = %s", res.Outcome)
	}
	if res.Signal != int(syscall.SIGKILL) {
		t.Fatalf("signal = %d, want SIGKILL", res.Signal)
	}
	if res.Duration < 200*time.Millisecond {
		t.Fatalf("killed after %v, before the grace period", res.Duration)
	}
}

func TestRunPreCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	spec := shSpec(t, `touch started`)
	res, err := Run(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != Cancelled {
		t.Fatalf("outcome = %s", res.Outcome)
	}
	if _, err := os.Stat(filepath.Join(spec.Dir, "started")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("worker ran despite a cancelled context: %v", err)
	}
	if _, err := os.Stat(spec.StdoutPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stdout created despite a cancelled context: %v", err)
	}
}

func TestTerminateGroupSignalsDirectChildOutsideGroup(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh not installed")
	}
	ready := filepath.Join(t.TempDir(), "ready")
	cmd := exec.Command(sh, "-c", `trap '' TERM; : > "$1"; while :; do sleep 1; done`, "sh", ready)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("helper shell never installed its TERM trap")
		}
		time.Sleep(5 * time.Millisecond)
	}
	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()
	start := time.Now()
	err = terminateGroup(pid, 150*time.Millisecond, waitCh)
	if errors.Is(err, errProcessNotReaped) {
		t.Fatalf("terminateGroup gave up without reaping: %v", err)
	}
	if _, signal := exitStatus(err); signal != int(syscall.SIGKILL) {
		t.Fatalf("wait error = %v, signal = %d, want SIGKILL", err, signal)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("termination took %v; direct child was not signalled", elapsed)
	}
	waitGone(t, pid, 2*time.Second)
}

func TestTerminateGroupBoundsWaitAfterKill(t *testing.T) {
	never := make(chan error)
	start := time.Now()
	err := terminateGroup(0x7fffffff, 20*time.Millisecond, never)
	if !errors.Is(err, errProcessNotReaped) {
		t.Fatalf("error = %v, want %v", err, errProcessNotReaped)
	}
	if elapsed := time.Since(start); elapsed > killReapTimeout+time.Second {
		t.Fatalf("terminateGroup blocked for %v", elapsed)
	}
}

func TestRunTimeoutBoundsSlowOnStart(t *testing.T) {
	spec := shSpec(t, `sleep 30`)
	spec.Timeout = 100 * time.Millisecond
	spec.GracePeriod = 100 * time.Millisecond
	spec.OnStart = func(ctx context.Context, pid int, startID string) error {
		time.Sleep(1500 * time.Millisecond)
		return nil
	}
	start := time.Now()
	res, err := Run(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != TimedOut {
		t.Fatalf("outcome = %s, want %s", res.Outcome, TimedOut)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("slow OnStart delayed timeout: %v", elapsed)
	}
	waitGone(t, res.PID, 2*time.Second)
}

func TestRunCancelableContextReachesOnStart(t *testing.T) {
	spec := shSpec(t, `sleep 30`)
	spec.Timeout = 100 * time.Millisecond
	spec.GracePeriod = 100 * time.Millisecond
	done := make(chan struct{})
	var hookErr error
	spec.OnStart = func(ctx context.Context, pid int, startID string) error {
		<-ctx.Done()
		hookErr = ctx.Err()
		close(done)
		return ctx.Err()
	}
	res, err := Run(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != TimedOut {
		t.Fatalf("outcome = %s, want %s", res.Outcome, TimedOut)
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("OnStart never observed its context cancellation")
	}
	if !errors.Is(hookErr, context.DeadlineExceeded) {
		t.Fatalf("OnStart context error = %v, want DeadlineExceeded", hookErr)
	}
	waitGone(t, res.PID, 2*time.Second)
}

func TestRunExitWinsOverSimultaneousCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	spec := shSpec(t, `exit 0`)
	entered := make(chan int, 1)
	release := make(chan struct{})
	released := false
	defer func() {
		if !released {
			close(release)
		}
	}()
	spec.OnStart = func(hookCtx context.Context, pid int, startID string) error {
		entered <- pid
		<-release
		return nil
	}
	type outcome struct {
		res Result
		err error
	}
	outcomes := make(chan outcome, 1)
	go func() {
		res, err := Run(ctx, spec)
		outcomes <- outcome{res, err}
	}()
	var pid int
	select {
	case pid = <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("OnStart was not called")
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		err := syscall.Kill(pid, 0)
		if errors.Is(err, syscall.ESRCH) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("worker %d did not exit", pid)
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	released = true
	close(release)
	select {
	case got := <-outcomes:
		if got.err != nil {
			t.Fatal(got.err)
		}
		if got.res.Outcome != Exited || got.res.ExitCode != 0 {
			t.Fatalf("outcome = %s, exit = %d; an observed exit must win over cancellation", got.res.Outcome, got.res.ExitCode)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return")
	}
}

func TestRunOnStartErrorTerminates(t *testing.T) {
	boom := errors.New("boom")
	spec := shSpec(t, `sleep 30`)
	spec.GracePeriod = 200 * time.Millisecond
	var startedPID int
	spec.OnStart = func(ctx context.Context, pid int, startID string) error {
		startedPID = pid
		return boom
	}
	_, err := Run(context.Background(), spec)
	if !errors.Is(err, boom) {
		t.Fatalf("error = %v", err)
	}
	if startedPID <= 0 {
		t.Fatalf("OnStart pid = %d", startedPID)
	}
	waitGone(t, startedPID, 2*time.Second)
}

func TestRunBoundsHookAfterChildExit(t *testing.T) {
	spec := shSpec(t, "exit 0")
	spec.Timeout = 150 * time.Millisecond
	release := make(chan struct{})
	defer close(release)
	spec.OnStart = func(context.Context, int, string) error { <-release; return nil }
	done := make(chan struct{})
	var r Result
	var e error
	go func() { defer close(done); r, e = Run(context.Background(), spec) }()
	select {
	case <-done:
		if e != nil || r.Outcome != Exited {
			t.Fatal(r.Outcome, e)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("exited child left supervisor waiting for OnStart")
	}
}

func TestObservedExitBeforeWaitPublication(t *testing.T) {
	cmd := exec.Command("sh", "-c", "exit 7")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	status := cmd.Wait()
	if status == nil {
		t.Fatal("missing failure status")
	}
	// Delay the result after the kernel has already reaped the child.
	published := make(chan error, 1)
	timer := time.AfterFunc(20*time.Millisecond, func() { published <- status })
	defer timer.Stop()
	if got, done := observedExit(cmd.Process, published); !done || got != status {
		t.Fatal(got, done)
	}
}
