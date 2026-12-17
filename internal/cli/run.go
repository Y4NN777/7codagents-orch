package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/execution"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"github.com/Y4NN777/7codagents-orch/internal/workspace"
)

// missionRun materialises a disposable workspace, moves the mission to
// Running, supervises the worker and records its observed outcome. The
// workspace is kept for inspection; it is never removed automatically.
func missionRun(open storeOpener, args []string) (any, error) {
	fs := newFlagSet("mission run")
	id := fs.String("id", "", "mission identifier")
	source := fs.String("source", "", "source directory to copy into the workspace")
	dest := fs.String("workspace", "", "destination workspace path; must not exist")
	timeout := fs.Duration("timeout", 0, "worker timeout (0 means no timeout)")
	if err := fs.Parse(args); err != nil {
		return nil, usagef("mission run: %v", err)
	}
	argv := fs.Args()
	if *id == "" || *source == "" || *dest == "" {
		return nil, usagef("mission run requires --id, --source and --workspace")
	}
	if len(argv) == 0 || strings.TrimSpace(argv[0]) == "" {
		return nil, usagef("mission run requires a worker command after --")
	}
	if *timeout < 0 {
		return nil, usagef("mission run: --timeout must not be negative")
	}
	return withStore(open, func(st store.Store) (any, error) {
		// SIGINT/SIGTERM cancel the supervised worker group. Store writes use a
		// background context so the outcome can still be recorded after a signal.
		runCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		ctx := context.Background()

		current, err := st.LoadMission(ctx, *id)
		if err != nil {
			return nil, storeError(err)
		}
		if current.State != mission.Ready && current.State != mission.Verifying {
			return nil, &codedError{
				code: ExitFailed,
				kind: "invalid_transition",
				err:  fmt.Errorf("%w: %s → Running", store.ErrInvalidTransition, current.State),
			}
		}

		ws, err := workspace.Materialize(*source, *dest)
		if err != nil {
			return nil, workspaceError(err)
		}

		m, attempt, _, err := st.BeginRun(ctx, *id, current.Revision, ws.Root, argv, time.Now())
		if err != nil {
			return nil, storeError(err)
		}

		runDir := filepath.Join(ws.Root, ".orch")
		if err := os.MkdirAll(runDir, 0o755); err != nil {
			return nil, failf("workspace", err)
		}
		stdoutPath := filepath.Join(runDir, "stdout.log")
		stderrPath := filepath.Join(runDir, "stderr.log")

		spec := execution.Spec{
			Argv:       argv,
			Dir:        ws.Root,
			StdoutPath: stdoutPath,
			StderrPath: stderrPath,
			Timeout:    *timeout,
			OnStart: func(hookCtx context.Context, pid int, identity string) error {
				return st.RecordProcess(hookCtx, *id, attempt.RunID, pid, identity)
			},
		}
		res, runErr := execution.Run(runCtx, spec)

		var runResult store.RunResult
		if runErr != nil {
			runResult = store.RunResult{
				Outcome:  store.RunFailed,
				ExitCode: -1,
				Reason:   "worker could not run: " + runErr.Error(),
			}
		} else {
			outcome, ok := storeOutcome(res.Outcome)
			if !ok {
				return nil, failf("execution", fmt.Errorf("unknown outcome %q", res.Outcome))
			}
			runResult = store.RunResult{
				Outcome:  outcome,
				ExitCode: res.ExitCode,
				Signal:   res.Signal,
				Reason:   runReason(res, *timeout),
			}
		}

		m, finished, event, err := st.FinishRun(ctx, *id, attempt.RunID, runResult, time.Now())
		if err != nil {
			return nil, storeError(err)
		}
		result := map[string]any{
			"mission":     m,
			"attempt":     finished,
			"event":       event,
			"outcome":     string(finished.Outcome),
			"workspace":   ws.Root,
			"revision":    ws.Revision,
			"stdout_path": stdoutPath,
			"stderr_path": stderrPath,
		}
		if runErr != nil {
			return result, &codedError{code: ExitFailed, kind: "worker_failed", err: runErr}
		}
		return result, runExitError(finished)
	})
}

func storeOutcome(o execution.Outcome) (store.RunOutcome, bool) {
	switch o {
	case execution.Exited:
		return store.RunExited, true
	case execution.Failed:
		return store.RunFailed, true
	case execution.TimedOut:
		return store.RunTimedOut, true
	case execution.Cancelled:
		return store.RunCancelled, true
	case execution.Signaled:
		return store.RunSignaled, true
	}
	return "", false
}

func runReason(r execution.Result, timeout time.Duration) string {
	switch r.Outcome {
	case execution.Exited:
		return ""
	case execution.Failed:
		return fmt.Sprintf("worker exited with code %d", r.ExitCode)
	case execution.Signaled:
		return fmt.Sprintf("worker terminated by signal %d", r.Signal)
	case execution.TimedOut:
		return fmt.Sprintf("worker timed out after %s", timeout)
	case execution.Cancelled:
		return "worker cancelled"
	}
	return string(r.Outcome)
}

// runExitError maps a recorded outcome to the CLI exit code and error kind.
func runExitError(a store.Attempt) error {
	switch a.Outcome {
	case store.RunExited:
		return nil
	case store.RunCancelled:
		return &codedError{code: ExitBlocked, kind: "worker_cancelled", err: errors.New("run cancelled")}
	case store.RunFailed, store.RunTimedOut, store.RunSignaled:
		return &codedError{
			code: ExitFailed,
			kind: "worker_" + string(a.Outcome),
			err:  fmt.Errorf("worker %s", a.Outcome),
		}
	}
	return failf("execution", fmt.Errorf("unknown recorded outcome %q", a.Outcome))
}

func workspaceError(err error) error {
	switch {
	case errors.Is(err, workspace.ErrInvalidSource), errors.Is(err, workspace.ErrOverlappingPaths):
		return &codedError{code: ExitUsage, kind: "invalid_workspace", err: err}
	case errors.Is(err, workspace.ErrDestinationExists):
		return &codedError{code: ExitFailed, kind: "workspace_exists", err: err}
	case errors.Is(err, workspace.ErrSymlink), errors.Is(err, workspace.ErrUnsupportedFile):
		return &codedError{code: ExitUnsupported, kind: "unsupported_source", err: err}
	default:
		return failf("workspace", err)
	}
}
