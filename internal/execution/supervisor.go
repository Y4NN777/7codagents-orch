package execution

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"time"
)

const defaultGracePeriod = 2 * time.Second

// Run starts the process, captures stdout and stderr to their files and waits
// for it to end. Cancellation of ctx and an elapsed Timeout terminate the
// whole process group: SIGTERM first, then SIGKILL after the grace period.
// Run returns once the direct child has been reaped.
func Run(ctx context.Context, spec Spec) (Result, error) {
	if err := spec.Validate(); err != nil {
		return Result{}, err
	}
	if ctx.Err() != nil {
		return Result{Outcome: Cancelled}, nil
	}
	stdout, err := os.OpenFile(spec.StdoutPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return Result{}, fmt.Errorf("open stdout: %w", err)
	}
	defer stdout.Close()
	stderr, err := os.OpenFile(spec.StderrPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return Result{}, fmt.Errorf("open stderr: %w", err)
	}
	defer stderr.Close()

	cmd := exec.Command(spec.Argv[0], spec.Argv[1:]...)
	cmd.Dir = spec.Dir
	cmd.Env = spec.Env
	if cmd.Env == nil {
		cmd.Env = DefaultEnv()
	}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	startedAt := time.Now().UTC()
	if err := cmd.Start(); err != nil {
		return Result{}, fmt.Errorf("start %s: %w", spec.Argv[0], err)
	}
	result := Result{
		PID:        cmd.Process.Pid,
		StartedAt:  startedAt,
		StdoutPath: spec.StdoutPath,
		StderrPath: spec.StderrPath,
	}
	// The timeout covers identity lookup, OnStart and the whole process life.
	// A separate timer could cancel the hook just before its own deadline.
	// Share the same notification and distinguish parent cancellation by cause.
	timeoutCause := errors.New("execution timeout")
	var hookCtx context.Context
	var cancelHook context.CancelFunc
	if spec.Timeout > 0 {
		hookCtx, cancelHook = context.WithTimeoutCause(ctx, spec.Timeout, timeoutCause)
	} else {
		hookCtx, cancelHook = context.WithCancel(ctx)
	}
	defer cancelHook()

	identity, err := ProcessIdentity(result.PID)
	if err != nil {
		_ = syscall.Kill(-result.PID, syscall.SIGKILL)
		_ = syscall.Kill(result.PID, syscall.SIGKILL)
		_ = cmd.Wait()
		return Result{}, fmt.Errorf("process identity: %w", err)
	}
	result.PIDStart = identity
	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()

	var onStartCh chan error
	if spec.OnStart != nil {
		onStartCh = make(chan error, 1)
		go func() {
			onStartCh <- spec.OnStart(hookCtx, result.PID, identity)
		}()
	}

	var (
		waitErr     error
		processDone bool
	)
loop:
	for {
		if processDone && onStartCh == nil {
			break
		}
		select {
		case err := <-onStartCh:
			onStartCh = nil
			if err != nil && hookCtx.Err() == nil {
				if !processDone {
					select {
					case waitErr = <-waitCh:
						processDone = true
						_ = syscall.Kill(-result.PID, syscall.SIGKILL)
					default:
						waitErr = terminateGroup(result.PID, spec.GracePeriod, waitCh)
						processDone = true
					}
				}
				return Result{}, fmt.Errorf("on start: %w", err)
			}
		case waitErr = <-waitCh:
			waitCh = nil
			processDone = true
			_ = syscall.Kill(-result.PID, syscall.SIGKILL)
		case <-hookCtx.Done():
			// A child already reaped keeps its exit status. Never wait past
			// the deadline for a callback that ignores its context.
			if processDone {
				break loop
			}
			if observed, exited := observedExit(cmd.Process, waitCh); exited {
				waitErr = observed
				_ = syscall.Kill(-result.PID, syscall.SIGKILL)
				break loop
			}
			result.Outcome = Cancelled
			if context.Cause(hookCtx) == timeoutCause {
				result.Outcome = TimedOut
			}
			waitErr = terminateGroup(result.PID, spec.GracePeriod, waitCh)
			break loop
		}
	}

	result.EndedAt = time.Now().UTC()
	result.Duration = result.EndedAt.Sub(result.StartedAt)
	result.ExitCode, result.Signal = exitStatus(waitErr)
	if result.Outcome == "" {
		switch {
		case waitErr == nil:
			result.Outcome = Exited
		case result.Signal != 0:
			result.Outcome = Signaled
		default:
			result.Outcome = Failed
		}
	}
	var exitErr *exec.ExitError
	if waitErr != nil && !errors.As(waitErr, &exitErr) {
		return result, fmt.Errorf("wait: %w", waitErr)
	}
	return result, nil
}

const killReapTimeout = time.Second

var errProcessNotReaped = errors.New("process not reaped after SIGKILL")

// Wait can reap the child before its goroutine publishes the exit status.
// Probe the original process handle before attributing an exit to a stop.
// A live child still takes the normal termination path, even if its TERM
// handler later exits successfully.
func observedExit(process *os.Process, waitCh <-chan error) (error, bool) {
	select {
	case err := <-waitCh:
		return err, true
	default:
	}
	err := process.Signal(syscall.Signal(0))
	if !errors.Is(err, os.ErrProcessDone) && !errors.Is(err, syscall.ESRCH) {
		return nil, false
	}
	select {
	case err := <-waitCh:
		return err, true
	case <-time.After(killReapTimeout):
		return fmt.Errorf("%w: pid %d", errProcessNotReaped, process.Pid), true
	}
}

// terminateGroup signals the process group and the direct child, waits up to
// grace, then forces both. Signalling the direct PID too covers a child that
// left its original process group with setsid or setpgid. Once the direct
// child is reaped, any straggler left in the group is killed. The wait for
// the single wait result is bounded so an unkillable child cannot hang the
// supervisor forever.
func terminateGroup(pid int, grace time.Duration, waitCh <-chan error) error {
	if grace <= 0 {
		grace = defaultGracePeriod
	}
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	_ = syscall.Kill(pid, syscall.SIGTERM)
	var waitErr error
	select {
	case waitErr = <-waitCh:
		_ = syscall.Kill(-pid, syscall.SIGKILL)
		return waitErr
	case <-time.After(grace):
	}
	_ = syscall.Kill(-pid, syscall.SIGKILL)
	_ = syscall.Kill(pid, syscall.SIGKILL)
	select {
	case waitErr = <-waitCh:
		return waitErr
	case <-time.After(killReapTimeout):
		return fmt.Errorf("%w: pid %d", errProcessNotReaped, pid)
	}
}

func exitStatus(waitErr error) (code, signal int) {
	if waitErr == nil {
		return 0, 0
	}
	var exitErr *exec.ExitError
	if errors.As(waitErr, &exitErr) {
		if status, ok := exitErr.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			return -1, int(status.Signal())
		}
		return exitErr.ExitCode(), 0
	}
	return -1, 0
}
