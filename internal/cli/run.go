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
func (a *App) missionRun(open storeOpener, args []string) (any, error) {
	fs := newFlagSet("mission run")
	id := fs.String("id", "", "mission identifier")
	source := fs.String("source", "", "source directory to copy into the workspace")
	dest := fs.String("workspace", "", "destination workspace path; must not exist")
	timeout := fs.Duration("timeout", 0, "worker timeout (0 means no timeout)")
	hostName := fs.String("host", "local", "execution mode: local or fake")
	scenario := fs.String("scenario", "", "fake host scenario (success, failure, crash, timeout)")
	assignment := fs.String("assignment", "", "assignment identifier for host runs")
	if err := fs.Parse(args); err != nil {
		return nil, usagef("mission run: %v", err)
	}
	argv := fs.Args()
	if *id == "" || *source == "" || *dest == "" {
		return nil, usagef("mission run requires --id, --source and --workspace")
	}
	if *timeout < 0 {
		return nil, usagef("mission run: --timeout must not be negative")
	}
	switch *hostName {
	case "local":
		if *scenario != "" || *assignment != "" {
			return nil, usagef("mission run: --scenario and --assignment require --host fake")
		}
		if len(argv) == 0 || strings.TrimSpace(argv[0]) == "" {
			return nil, usagef("mission run requires a worker command after --")
		}
	case "fake":
		if a.Fake == nil {
			return nil, &codedError{code: ExitUnsupported, kind: "unsupported", err: errors.New("fake host adapter is not configured")}
		}
		if *scenario == "" {
			*scenario = "success"
		}
		switch *scenario {
		case "success", "failure", "crash", "timeout":
		default:
			return nil, usagef("mission run: unknown fake scenario %q", *scenario)
		}
		if *assignment == "" {
			*assignment = "default"
		}
		if len(argv) == 0 {
			argv = []string{"fake-agent", "--noop"}
		} else if strings.TrimSpace(argv[0]) == "" {
			return nil, usagef("mission run requires a non-empty simulated argv")
		}
	case "claude", "claude-code", "codex":
		return nil, &codedError{code: ExitUnsupported, kind: "unsupported",
			err: errors.New("mission run: native hosts require an isolation boundary and explicit opt-in; only --host fake is wired for mission execution")}
	default:
		return nil, usagef("mission run: unknown host %q (want local or fake)", *hostName)
	}
	if *hostName == "fake" {
		return a.missionRunHost(open, *id, *source, *dest, *hostName, *scenario, *assignment, argv, *timeout)
	}
	return withStore(open, func(st store.Store) (any, error) {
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
		discardWorkspace := func() { _ = ws.Remove() }

		// Handle cancellation only once the copy exists: a signal during
		// materialisation uses the default handler instead of starting a run
		// that would immediately record a synthetic cancellation.
		runCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()

		// Prepare the run metadata and stream files before opening the
		// attempt, so a filesystem failure cannot leave the mission Running.
		runDir := filepath.Join(ws.Root, ".orch")
		stdoutPath := filepath.Join(runDir, "stdout.log")
		stderrPath := filepath.Join(runDir, "stderr.log")
		if err := prepareRunDir(runDir, stdoutPath, stderrPath); err != nil {
			discardWorkspace()
			return nil, failf("workspace", err)
		}
		if runCtx.Err() != nil {
			discardWorkspace()
			return nil, &codedError{code: ExitBlocked, kind: "worker_cancelled", err: errors.New("run cancelled before start")}
		}

		m, attempt, _, err := st.BeginRun(ctx, *id, current.Revision, ws.Root, argv, time.Now())
		if err != nil {
			// The attempt was never opened; do not leave a fresh workspace
			// behind for a run that does not exist in the journal.
			discardWorkspace()
			return nil, storeError(err)
		}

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
				// Never return with an open attempt: close it as failed so the
				// mission does not stay Running without a supervisor.
				runErr = fmt.Errorf("execution returned unknown outcome %q", res.Outcome)
				runResult = store.RunResult{
					Outcome:  store.RunFailed,
					ExitCode: -1,
					Reason:   "worker could not run: " + runErr.Error(),
				}
			} else {
				runResult = store.RunResult{
					Outcome:  outcome,
					ExitCode: res.ExitCode,
					Signal:   res.Signal,
					Reason:   runReason(res, *timeout),
				}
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

// prepareRunDir creates the per-run metadata directory and verifies that both
// stream logs can be opened before an attempt is recorded.
func prepareRunDir(runDir, stdoutPath, stderrPath string) error {
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		return err
	}
	for _, path := range []string{stdoutPath, stderrPath} {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
	}
	return nil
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
