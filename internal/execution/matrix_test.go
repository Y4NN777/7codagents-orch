package execution

import (
	"context"
	"syscall"
	"testing"
	"time"
)

func TestRunExternalKill(t *testing.T) {
	spec := shSpec(t, `sleep 30`)
	spec.GracePeriod = 200 * time.Millisecond
	started := make(chan int, 1)
	spec.OnStart = func(ctx context.Context, pid int, identity string) error {
		started <- pid
		return nil
	}

	type outcome struct {
		res Result
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		res, err := Run(context.Background(), spec)
		done <- outcome{res, err}
	}()

	var pid int
	select {
	case pid = <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("worker did not start")
	}
	if err := syscall.Kill(-pid, syscall.SIGKILL); err != nil {
		t.Fatalf("external kill: %v", err)
	}
	select {
	case got := <-done:
		if got.err != nil {
			t.Fatal(got.err)
		}
		if got.res.Outcome != Signaled {
			t.Fatalf("outcome = %s", got.res.Outcome)
		}
		if got.res.Signal != int(syscall.SIGKILL) {
			t.Fatalf("signal = %d, want SIGKILL", got.res.Signal)
		}
		if got.res.ExitCode != -1 {
			t.Fatalf("exit code = %d", got.res.ExitCode)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("Run did not return after external kill")
	}
}

func TestRunSupervisionMatrix(t *testing.T) {
	cases := []struct {
		name     string
		script   string
		setup    func(*Spec) context.Context
		outcome  Outcome
		exitCode int
		signal   int
	}{
		{
			name: "success", script: `exit 0`,
			setup:    func(*Spec) context.Context { return context.Background() },
			outcome:  Exited,
			exitCode: 0,
		},
		{
			name: "failure", script: `exit 7`,
			setup:    func(*Spec) context.Context { return context.Background() },
			outcome:  Failed,
			exitCode: 7,
		},
		{
			name: "signal", script: `kill -TERM $$`,
			setup:    func(*Spec) context.Context { return context.Background() },
			outcome:  Signaled,
			exitCode: -1,
			signal:   int(syscall.SIGTERM),
		},
		{
			name: "timeout", script: `sleep 30`,
			setup: func(s *Spec) context.Context {
				s.Timeout = 150 * time.Millisecond
				return context.Background()
			},
			outcome:  TimedOut,
			exitCode: -1,
			signal:   int(syscall.SIGTERM),
		},
		{
			name: "cancelled", script: `sleep 30`,
			setup: func(s *Spec) context.Context {
				ctx, cancel := context.WithCancel(context.Background())
				time.AfterFunc(100*time.Millisecond, cancel)
				t.Cleanup(cancel)
				return ctx
			},
			outcome:  Cancelled,
			exitCode: -1,
			signal:   int(syscall.SIGTERM),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spec := shSpec(t, tc.script)
			ctx := tc.setup(&spec)
			res, err := Run(ctx, spec)
			if err != nil {
				t.Fatal(err)
			}
			if res.Outcome != tc.outcome {
				t.Fatalf("outcome = %s, want %s", res.Outcome, tc.outcome)
			}
			if res.ExitCode != tc.exitCode {
				t.Fatalf("exit code = %d, want %d", res.ExitCode, tc.exitCode)
			}
			if res.Signal != tc.signal {
				t.Fatalf("signal = %d, want %d", res.Signal, tc.signal)
			}
			waitGone(t, res.PID, 2*time.Second)
		})
	}
}
