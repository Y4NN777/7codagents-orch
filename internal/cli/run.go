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

	"github.com/Y4NN777/7codagents-orch/internal/coordination"
	"github.com/Y4NN777/7codagents-orch/internal/execution"
	"github.com/Y4NN777/7codagents-orch/internal/host"
	"github.com/Y4NN777/7codagents-orch/internal/host/codex"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"github.com/Y4NN777/7codagents-orch/internal/workspace"
)

const maxNativePromptBytes = 64 << 10

// missionRun materialises a disposable workspace, moves the mission to
// Running, supervises the worker and records its observed outcome. The
// workspace is kept for inspection; it is never removed automatically.
func (a *App) missionRun(open storeOpener, args []string) (any, error) {
	fs := newFlagSet("mission run")
	compiled := contextFlags(fs)
	durable := durableFlags(fs)
	id := fs.String("id", "", "mission identifier")
	source := fs.String("source", "", "source directory to copy into the workspace")
	dest := fs.String("workspace", "", "destination workspace path; must not exist")
	timeout := fs.Duration("timeout", 0, "worker timeout (0 means no timeout)")
	hostName := fs.String("host", "local", "execution mode: local, fake, mixed, batch or a native adapter")
	scenario := fs.String("scenario", "", "fake host scenario (success, failure, crash, timeout)")
	assignment := fs.String("assignment", "", "assignment identifier for host runs")
	prompt := fs.String("prompt", "", "prompt text for native hosts (visible in process list; prefer --prompt-file)")
	promptFile := fs.String("prompt-file", "", "file containing the prompt for native hosts")
	nativeOptIn := fs.Bool("native-opt-in", false, "explicitly authorize a real native host launch that may contact a provider and incur cost")
	parallel := fs.Int("parallel", 0, "maximum simultaneous batch workers")
	digestFile := fs.String("digest-file", "", "directly fingerprint a native output file")
	authorization := fs.String("authorize", "", "approval digest for this launch")
	isolate := fs.Bool("isolate", false, "run a local worker inside a verified isolation boundary (ORCH_ISOLATION or bwrap)")
	if err := fs.Parse(args); err != nil {
		return nil, usagef("mission run: %v", err)
	}
	if err := compiled.validate(fs, *hostName, *prompt, *promptFile); err != nil {
		return nil, err
	}
	if durable.redirect != 0 && (durable.from == "" || *promptFile == "" && compiled.digest == "") {
		return nil, usagef("--redirect requires a positive ID, --resume-from and either --prompt-file or a reviewed context")
	}
	if err := durable.validate(*hostName, *source, *digestFile); err != nil {
		return nil, err
	}
	argv := fs.Args()
	if *id == "" || (*source == "" && durable.from == "") || *dest == "" {
		return nil, usagef("mission run requires --id, --source and --workspace")
	}
	if *timeout < 0 {
		return nil, usagef("mission run: --timeout must not be negative")
	}
	var (
		adapter       host.Host
		canonical     = *hostName
		native        bool
		nativeText    string
		localBoundary string
	)
	if *hostName == "batch" {
		if *parallel < 1 || *parallel > coordination.MaxParallel || *timeout <= 0 || *scenario != "" || *assignment != "" || *prompt != "" || *promptFile != "" || *isolate || *nativeOptIn || *digestFile != "" || len(argv) != 0 {
			return nil, usagef("batch requires --parallel 1..8 and positive --timeout without host options or argv")
		}
		return missionBatch(open, *id, *source, *dest, *authorization, *timeout, *parallel)
	}
	if *parallel != 0 {
		return nil, usagef("--parallel requires --host batch")
	}
	switch *hostName {
	case "local":
		if *scenario != "" || *assignment != "" || *prompt != "" || *promptFile != "" || *nativeOptIn {
			return nil, usagef("mission run: --scenario, --assignment, --prompt, --prompt-file and --native-opt-in require a host adapter")
		}
		if len(argv) == 0 || strings.TrimSpace(argv[0]) == "" {
			return nil, usagef("mission run requires a worker command after --")
		}
		if *isolate {
			boundary, err := resolveLocalBoundary()
			if err != nil {
				return nil, err
			}
			localBoundary = boundary
		}
	case "mixed":
		if *assignment == "" || *scenario != "" || *prompt != "" || *promptFile != "" || *nativeOptIn || *isolate || len(argv) != 0 || *timeout <= 0 {
			return nil, usagef("mixed requires --assignment and positive --timeout, without adapter options or argv")
		}
		argv = []string{*assignment}
	case "fake":
		if *prompt != "" || *promptFile != "" || *nativeOptIn {
			return nil, usagef("mission run: --prompt, --prompt-file and --native-opt-in require a native host")
		}
		if *isolate {
			return nil, usagef("mission run: --isolate requires --host local")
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
		canonical = "fake"
		adapter = a.Fake
		if adapter == nil {
			return nil, &codedError{code: ExitUnsupported, kind: "unsupported", err: errors.New("fake host adapter is not configured")}
		}
	case "claude", "claude-code", "codex":
		native = true
		if *hostName == "claude" {
			canonical = "claude-code"
		}
		if *scenario != "" {
			return nil, usagef("mission run: --scenario requires --host fake")
		}
		if *isolate {
			return nil, usagef("mission run: --isolate requires --host local; native hosts always require isolation")
		}
		if !*nativeOptIn {
			return nil, usagef("mission run: native hosts require explicit --native-opt-in (may contact a provider and incur cost)")
		}
		if len(argv) > 0 {
			return nil, usagef("mission run: native hosts accept no argv after --; use --prompt or --prompt-file")
		}
		if *timeout <= 0 {
			return nil, usagef("mission run: native hosts require a positive --timeout deadline")
		}
		if compiled.digest == "" {
			text, err := readNativePrompt(*prompt, *promptFile)
			if err != nil {
				return nil, err
			}
			nativeText = text
		}
		if *assignment == "" {
			*assignment = "default"
		}
		if canonical == "claude-code" {
			adapter = a.Claude
		} else {
			adapter = a.Codex
			if durable.dir != "" {
				if _, ok := adapter.(*codex.Host); ok {
					adapter = rollingAdapter()
					defer adapter.(*codex.Host).ForgetRollout()
				}
			}
		}
		if adapter == nil {
			return nil, &codedError{code: ExitUnsupported, kind: "unsupported", err: fmt.Errorf("native host %s adapter is not configured", canonical)}
		}
		// Probe is local-only (version + isolation boundary probe). Refuse
		// before creating a workspace or state when launch is unsupported.
		caps := adapter.Probe()
		if caps.Launch == host.Unsupported || durable.from != "" && caps.Resume == host.Unsupported {
			detail := caps.Detail
			if detail == "" {
				detail = "adapter or isolation boundary is unavailable"
			}
			return nil, &codedError{code: ExitUnsupported, kind: "unsupported",
				err: fmt.Errorf("mission run: native host %s cannot launch: %s", canonical, detail)}
		}
	default:
		return nil, usagef("mission run: unknown host %q (want local, fake, mixed, batch, claude-code or codex)", *hostName)
	}
	if *digestFile != "" && (!native || !filepath.IsLocal(*digestFile) || filepath.Base(*digestFile) != *digestFile || strings.HasPrefix(*digestFile, ".")) {
		return nil, usagef("--digest-file requires a native host and a visible workspace leaf")
	}
	if *hostName == "mixed" || *hostName == "fake" || native {
		return a.missionRunHost(open, adapter, canonical, *id, *source, *dest, *scenario, *assignment, nativeText, argv, *timeout, *authorization, *digestFile, compiled, durable)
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

		ws, input, err := prepareWorkspace(st, current, *source, *dest, "local", *authorization, *timeout, localBoundary == "/usr/bin/bwrap", nil, append([]string{localBoundary}, argv...)...)
		if err != nil {
			return nil, err
		}
		discardWorkspace := func() { _ = ws.Remove() }

		// Handle cancellation only once the copy exists: a signal during
		// materialisation uses the default handler instead of starting a run
		// that would immediately record a synthetic cancellation.
		runCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()

		// Prepare the run metadata and stream files before opening the
		// attempt, so a filesystem failure cannot leave the mission Running.
		runArgv := argv
		if localBoundary != "" {
			runArgv = wrapLocalArgv(localBoundary, ws.Root, argv)
		}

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

		m, attempt, _, err := st.BeginLocalRun(ctx, *id, current.Revision, input, runArgv, time.Now())
		if err != nil {
			// The attempt was never opened; do not leave a fresh workspace
			// behind for a run that does not exist in the journal.
			discardWorkspace()
			return nil, storeError(err)
		}

		spec := execution.Spec{
			Argv:       runArgv,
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

// readNativePrompt resolves the explicit prompt for a native host launch. It
// is kept out of argv and errors so it is not recorded in the attempt journal.
func readNativePrompt(prompt, promptFile string) (string, error) {
	if prompt != "" && promptFile != "" {
		return "", usagef("mission run: --prompt and --prompt-file are mutually exclusive")
	}
	if prompt == "" && promptFile == "" {
		return "", usagef("mission run: native hosts require --prompt or --prompt-file")
	}
	text := prompt
	if promptFile != "" {
		data, err := os.ReadFile(promptFile)
		if err != nil {
			return "", usagef("mission run: --prompt-file: %v", err)
		}
		if len(data) > maxNativePromptBytes {
			return "", usagef("mission run: prompt exceeds %d bytes", maxNativePromptBytes)
		}
		text = string(data)
	}
	if len(text) > maxNativePromptBytes {
		return "", usagef("mission run: prompt exceeds %d bytes", maxNativePromptBytes)
	}
	if strings.TrimSpace(text) == "" {
		return "", usagef("mission run: prompt must not be empty")
	}
	return text, nil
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
