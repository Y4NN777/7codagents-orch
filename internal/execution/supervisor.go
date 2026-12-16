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

// Run starts the process, captures stdout and stderr to their files and waits
// for it to end on its own. Timeout and cancellation arrive in a later slice:
// this one only observes a process that terminates by itself.
func Run(_ context.Context, spec Spec) (Result, error) {
	if err := spec.Validate(); err != nil {
		return Result{}, err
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
	waitErr := cmd.Wait()

	result.EndedAt = time.Now().UTC()
	result.Duration = result.EndedAt.Sub(result.StartedAt)
	result.ExitCode, result.Signal = exitStatus(waitErr)
	switch {
	case waitErr == nil:
		result.Outcome = Exited
	case result.Signal != 0:
		result.Outcome = Signaled
	default:
		result.Outcome = Failed
	}
	var exitErr *exec.ExitError
	if waitErr != nil && !errors.As(waitErr, &exitErr) {
		return result, fmt.Errorf("wait: %w", waitErr)
	}
	return result, nil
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
