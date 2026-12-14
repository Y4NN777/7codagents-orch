package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/execution"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"github.com/Y4NN777/7codagents-orch/internal/workspace"
)

func (a *App) missionRun(st store.Store, args []string) (any, error) {
	if len(args) == 0 {
		return nil, usagef("mission run requires start | show | cancel | reconcile")
	}
	fs := newFlagSet("mission run " + args[0])
	id := fs.String("id", "", "mission identifier")
	runID := fs.String("run", "", "stable attempt identifier")
	var assignment, source *string
	var expect *int64
	var timeout *time.Duration
	var advisory, required, stop *bool
	switch args[0] {
	case "start":
		assignment = fs.String("assignment", "", "assignment identifier")
		source = fs.String("source", "", "trusted exported snapshot")
		expect = fs.Int64("expect", 0, "expected mission revision")
		timeout = fs.Duration("timeout", 30*time.Second, "local process deadline, at most 24h")
		advisory = fs.Bool("advisory", false, "consent to execution without worker isolation")
		required = fs.Bool("require-isolation", false, "require enforced worker isolation")
	case "show", "cancel":
	case "reconcile":
		stop = fs.Bool("stop", false, "stop the verified live process before reconciling")
	default:
		return nil, usagef("unknown mission run command %q", args[0])
	}
	if err := fs.Parse(args[1:]); err != nil {
		return nil, usagef("%s: %v", fs.Name(), err)
	}
	if !mission.ValidID(*id) || !mission.ValidID(*runID) {
		return nil, usagef("valid --id and --run required")
	}
	if args[0] != "start" && fs.NArg() > 0 {
		return nil, usagef("unexpected argument %q", fs.Arg(0))
	}
	ctx := a.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	if args[0] == "show" {
		r, err := st.LoadRun(ctx, *id, *runID)
		if err != nil {
			return nil, storeError(err)
		}
		return r, nil
	}
	if a.databasePath() == ":memory:" {
		return nil, usagef("managed execution requires a durable database path")
	}
	db, err := filepath.Abs(a.databasePath())
	if err != nil {
		return nil, failf("path", err)
	}
	db, err = filepath.EvalSymlinks(db)
	if err != nil {
		return nil, failf("path", err)
	}
	if args[0] == "cancel" {
		return requestCancellation(ctx, st, *id, *runID)
	}
	if args[0] == "start" {
		if *required {
			return nil, &codedError{code: ExitUnsupported, kind: "unsupported", err: execution.ErrUnsupported}
		}
		if !*advisory {
			return nil, &codedError{code: ExitBlocked, kind: "advisory_consent", err: execution.ErrAdvisory}
		}
		if !mission.ValidID(*assignment) || *source == "" || *expect < 1 || *timeout <= 0 || *timeout > 24*time.Hour || fs.NArg() == 0 || !filepath.IsAbs(fs.Arg(0)) {
			return nil, usagef("--assignment, --source, --expect, bounded --timeout and an absolute executable after -- are required")
		}
	}
	unlock, err := execution.Lock(db + ".controller.lock")
	if err != nil {
		if errors.Is(err, execution.ErrUnsupported) {
			return nil, &codedError{code: ExitUnsupported, kind: "unsupported", err: err}
		}
		return nil, &codedError{code: ExitInconsistent, kind: "controller_busy", err: err}
	}
	defer unlock()
	if args[0] == "reconcile" {
		return reconcileRun(ctx, st, *id, *runID, *stop)
	}
	m, err := st.LoadMission(ctx, *id)
	if err != nil {
		return nil, storeError(err)
	}
	if m.Revision != *expect {
		return nil, storeError(store.ErrStaleRevision)
	}
	if m.State != mission.Ready {
		return nil, storeError(store.ErrMissionState)
	}
	tasks, _, err := st.Tasks(ctx, *id)
	if err != nil {
		return nil, storeError(err)
	}
	if len(tasks) > 0 {
		return nil, storeError(store.ErrTaskDispatchUnsupported)
	}
	if _, err := st.LoadRun(ctx, *id, *runID); err == nil {
		return nil, storeError(store.ErrRunExists)
	} else if !errors.Is(err, store.ErrNotFound) {
		return nil, storeError(err)
	}
	root := db + ".runtime"
	w, err := workspace.Prepare(ctx, workspace.Spec{Root: filepath.Join(root, "workspaces"), Source: *source, MissionID: *id, AssignmentID: *assignment})
	if err != nil {
		return nil, failf("workspace", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "runs"), 0o700); err != nil {
		return nil, failf("runtime", err)
	}
	stateDir := filepath.Join(root, "runs", *runID)
	observe := func(r execution.Record) error {
		persistCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if r.State == "Intent" {
			return st.BeginRun(persistCtx, *expect, r, time.Now())
		}
		return st.SaveRun(persistCtx, r.Revision-1, r, time.Now())
	}
	r, runErr := execution.Run(ctx, execution.Spec{ID: *runID, MissionID: *id, AssignmentID: *assignment, Workspace: w.Path, StateDir: stateDir, Argv: fs.Args(), Deadline: time.Now().Add(*timeout), AllowAdvisory: true, CancelFile: filepath.Join(stateDir, "cancel.request")}, observe)
	if r.ID == "" {
		return nil, failf("execution", runErr)
	}
	result, loadErr := runResult(st, *id, r)
	if runErr != nil {
		if errors.Is(runErr, store.ErrTaskDispatchUnsupported) {
			return result, storeError(runErr)
		}
		if r.State == "Uncertain" || errors.Is(runErr, store.ErrRunState) || errors.Is(runErr, store.ErrRunExists) || errors.Is(runErr, store.ErrStaleRevision) {
			return result, &codedError{code: ExitInconsistent, kind: "run_state", err: errors.Join(runErr, loadErr)}
		}
		return result, failf("execution", errors.Join(runErr, loadErr))
	}
	if loadErr != nil {
		return result, storeError(loadErr)
	}
	if r.State != "Finished" || !r.TerminationConfirmed {
		return result, &codedError{code: ExitInconsistent, kind: "run_state", err: execution.ErrUncertain}
	}
	if r.Reason != "exited" || r.ExitCode == nil || *r.ExitCode != 0 {
		return result, failf("run_failed", fmt.Errorf("run stopped: %s", r.Reason))
	}
	return result, nil
}

func runResult(st store.Store, id string, r execution.Record) (any, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	m, err := st.LoadMission(ctx, id)
	if err != nil {
		return map[string]any{"run": r}, err
	}
	return map[string]any{"run": r, "mission": m}, nil
}

func requestCancellation(ctx context.Context, st store.Store, id, runID string) (any, error) {
	r, err := st.LoadRun(ctx, id, runID)
	if err != nil {
		return nil, storeError(err)
	}
	if r.State == "Finished" {
		return map[string]any{"run_id": runID, "requested": false, "termination_confirmed": r.TerminationConfirmed}, nil
	}
	file, err := os.OpenFile(filepath.Join(r.StateDir, "cancel.request"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return map[string]any{"run_id": runID, "requested": true, "termination_confirmed": false}, nil
	}
	if err != nil {
		return nil, failf("cancel_request", err)
	}
	_, writeErr := file.WriteString("requested\n")
	syncErr := file.Sync()
	closeErr := file.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		return nil, failf("cancel_request", err)
	}
	return map[string]any{"run_id": runID, "requested": true, "termination_confirmed": false}, nil
}

func reconcileRun(ctx context.Context, st store.Store, id, runID string, stop bool) (any, error) {
	r, err := st.LoadRun(ctx, id, runID)
	if err != nil {
		return nil, storeError(err)
	}
	if r.State == "Finished" {
		return runResult(st, id, r)
	}
	status, inspectErr := execution.Inspect(r.Process)
	r.State, r.Reason = "Uncertain", "identity_unknown"
	if r.Process.PID == 0 {
		r.Reason = "launch_unknown"
	}
	if inspectErr == nil && status == "gone" {
		r.State, r.Reason, r.TerminationConfirmed = "Finished", "controller_crash", true
	}
	if inspectErr == nil && status == "live" {
		r.Reason = "live_process"
		if stop {
			stopCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			stopErr := execution.Stop(stopCtx, r.Process, 200*time.Millisecond)
			cancel()
			r.CancellationRequested = true
			if stopErr == nil {
				r.State, r.Reason, r.TerminationConfirmed = "Finished", "reconciled", true
			} else {
				inspectErr = stopErr
				r.Reason = "termination_unconfirmed"
			}
		}
	}
	r.Revision++
	persistCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := st.SaveRun(persistCtx, r.Revision-1, r, time.Now()); err != nil {
		return nil, storeError(err)
	}
	result, err := runResult(st, id, r)
	if err != nil {
		return result, storeError(err)
	}
	if r.State == "Uncertain" {
		return result, &codedError{code: ExitInconsistent, kind: "unresolved", err: errors.Join(execution.ErrUncertain, inspectErr)}
	}
	return result, nil
}
