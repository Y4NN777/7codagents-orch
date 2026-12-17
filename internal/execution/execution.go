// Package execution supervises one worker process: start, stream capture,
// timeout, cancellation, process-group termination and exit classification.
package execution

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Outcome classifies how a supervised process ended.
type Outcome string

// Outcomes. A clean exit does not mean the work succeeded; verification is a
// separate responsibility.
const (
	Exited    Outcome = "exited"
	Failed    Outcome = "failed"
	TimedOut  Outcome = "timed_out"
	Cancelled Outcome = "cancelled"
	Signaled  Outcome = "signaled"
)

// Valid reports whether o is a known outcome.
func (o Outcome) Valid() bool {
	switch o {
	case Exited, Failed, TimedOut, Cancelled, Signaled:
		return true
	}
	return false
}

// Spec describes one supervised process. Argv is passed directly to exec, never
// through a shell.
type Spec struct {
	Argv        []string
	Dir         string
	Env         []string
	Timeout     time.Duration
	StdoutPath  string
	StderrPath  string
	GracePeriod time.Duration
	// OnStart runs after the process starts and before it is awaited. It
	// receives a context canceled at timeout/cancellation, the PID and its
	// boot_id:starttime identity so the attempt can be reconciled. An error
	// terminates the process group and fails the run.
	OnStart func(ctx context.Context, pid int, startID string) error
}

// ErrInvalidSpec is returned for a spec that cannot be supervised safely.
var ErrInvalidSpec = errors.New("invalid execution spec")

// Validate checks the spec without starting anything.
func (s Spec) Validate() error {
	if len(s.Argv) == 0 || strings.TrimSpace(s.Argv[0]) == "" {
		return fmt.Errorf("%w: empty argv", ErrInvalidSpec)
	}
	if strings.TrimSpace(s.Dir) == "" {
		return fmt.Errorf("%w: empty working directory", ErrInvalidSpec)
	}
	info, err := os.Stat(s.Dir)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidSpec, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("%w: %s is not a directory", ErrInvalidSpec, s.Dir)
	}
	if s.Timeout < 0 {
		return fmt.Errorf("%w: negative timeout", ErrInvalidSpec)
	}
	if strings.TrimSpace(s.StdoutPath) == "" || strings.TrimSpace(s.StderrPath) == "" {
		return fmt.Errorf("%w: stdout and stderr paths are required", ErrInvalidSpec)
	}
	stdoutAbs, err := filepath.Abs(s.StdoutPath)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidSpec, err)
	}
	stderrAbs, err := filepath.Abs(s.StderrPath)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidSpec, err)
	}
	if stdoutAbs == stderrAbs {
		return fmt.Errorf("%w: stdout and stderr must use different paths", ErrInvalidSpec)
	}
	if s.GracePeriod < 0 {
		return fmt.Errorf("%w: negative grace period", ErrInvalidSpec)
	}
	return nil
}

// Result is the observed end of a supervised process.
type Result struct {
	Outcome    Outcome
	ExitCode   int
	Signal     int
	PID        int
	PIDStart   string
	StartedAt  time.Time
	EndedAt    time.Time
	Duration   time.Duration
	StdoutPath string
	StderrPath string
}

// DefaultEnv is the minimal environment given to a worker unless the caller
// supplies one explicitly.
func DefaultEnv() []string {
	env := []string{"LANG=C.UTF-8", "TZ=UTC"}
	for _, key := range []string{"PATH", "HOME", "TMPDIR"} {
		if value := os.Getenv(key); value != "" {
			env = append(env, key+"="+value)
		}
	}
	return env
}
