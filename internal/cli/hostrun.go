package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/execution"
	"github.com/Y4NN777/7codagents-orch/internal/host"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"github.com/Y4NN777/7codagents-orch/internal/workspace"
)

// missionRunHost executes a mission attempt through a host adapter while the
// controller owns durable run identity and lifecycle events. The controller
// writes run.started, appends non-control observations idempotently and writes
// run.terminated; adapter copies of run.started/run.terminated are validated
// but never appended as observations.
func (a *App) missionRunHost(open storeOpener, adapter host.Host, hostName, id, source, dest, scenario, assignment, prompt string, argv []string, timeout time.Duration, authorization, digestFile string, compiled *contextRequest, durable *durableRun) (any, error) {
	if adapter == nil && hostName != "mixed" {
		return nil, &codedError{code: ExitUnsupported, kind: "unsupported", err: errors.New("host adapter is not configured")}
	}
	return withStore(open, func(st store.Store) (any, error) {
		ctx := context.Background()
		current, err := st.LoadMission(ctx, id)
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
		if compiled.extra.summary && (durable.dir == "" || durable.from == "") {
			return nil, blockedTurn()
		}
		var manifest *store.ContextManifest
		if compiled.extra.history == "sqlite:start" || compiled.extra.history == "sqlite:resume" {
			x := compiled.extra
			if durable.dir == "" || x.workload != assignment || x.tokens.Model != durable.model || (x.history == "sqlite:resume") != (durable.from != "") || store.CostProvider(x.basis) != hostName {
				return nil, blockedTurn()
			}
		}
		if compiled.digest != "" {
			options := compiled.options
			options.Resumed = durable.from != ""
			result, err := a.compileCurrent(st, id, compiled.query, options, compiled.extra)
			if err != nil {
				return nil, err
			}
			if result.Digest != compiled.digest || result.Revision != current.Revision {
				return nil, &codedError{code: ExitBlocked, kind: "context_changed", err: errors.New("context differs from preview")}
			}
			prompt = result.Text
			manifest = &store.ContextManifest{SkillDiscovery: result.SkillDiscovery, Inputs: result.Inputs, Model: result.Model, Tokenizer: result.Encoding, Tokens: result.Tokens, TokenLimit: result.TokenLimit, Version: result.Version, Scope: result.Scope, Revision: result.Revision, Format: result.Format, Digest: result.Digest, Canonical: result.Canonical, Sources: result.Sources}
		}
		details := append([]string{assignment, scenario, prompt, digestFile}, argv...)
		if durable.dir != "" {
			details = append(details, durable.dir, durable.from, durable.model, fmt.Sprint(durable.limit), fmt.Sprint(durable.reserve))
		}
		if durable.redirect != 0 {
			details = append(details, "redirect", fmt.Sprint(durable.redirect))
		}
		ws, input, err := prepareTurn(st, current, source, dest, hostName, authorization, timeout, hostName == "codex" || hostName == "claude-code", nil, durable.from != "", details...)
		if err != nil {
			return nil, err
		}
		input.Context = manifest
		discardWorkspace := func() {
			if durable.from == "" {
				_ = ws.Remove()
			}
		}
		if durable.dir != "" {
			defer func() {
				if durable.lease != nil {
					durable.lease.Close()
				}
			}()
			if err := durable.prepare(st, id, hostName, assignment, &input, adapter); err != nil {
				discardWorkspace()
				return nil, err
			}
			if durable.redirect != 0 {
				input.Native.RedirectID = durable.redirect
				input.Native.PromptDigest = textDigest(prompt)
			}
			ws.Revision = input.Revision
		}

		plan := nativePlan{file: digestFile, assignment: assignment, provider: hostName}
		if digestFile != "" {
			if err := plan.authorize(current, input.Request); err != nil {
				discardWorkspace()
				return nil, storeError(err)
			}
		}
		runCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()

		runDir := filepath.Join(ws.Root, ".orch")
		if err := os.MkdirAll(runDir, 0o755); err != nil {
			discardWorkspace()
			return nil, failf("workspace", err)
		}
		if runCtx.Err() != nil {
			discardWorkspace()
			return nil, &codedError{code: ExitBlocked, kind: "worker_cancelled", err: errors.New("run cancelled before start")}
		}

		gate, ok := adapter.(interface{ RegistersBeforeExec() bool })
		gated := input.Native != nil && ok && gate.RegistersBeforeExec()
		if gated {
			pid := os.Getpid()
			identity, e := execution.ProcessIdentity(pid)
			if e != nil {
				discardWorkspace()
				return nil, blockedTurn()
			}
			input.Native.GatePID = pid
			input.Native.GateIdentity = identity
		}
		m, attempt, _, err := st.BeginHostRun(ctx, id, current.Revision, input, argv, hostName, time.Now())
		if err != nil {
			discardWorkspace()
			return nil, storeError(err)
		}

		if hostName == "mixed" {
			return finishControlled(runCtx, st, m, attempt, ws, assignment, input, nil)
		}
		spec := host.LaunchSpec{
			AssignmentID: assignment,
			MissionID:    id,
			Workspace:    ws.Root,
			Prompt:       prompt,
			Argv:         argv,
			Scenario:     scenario,
			RunID:        attempt.RunID,
			Attempt:      attempt.Attempt,
		}
		if timeout > 0 {
			spec.Deadline = time.Now().Add(timeout)
		}
		var registeredPID int
		var registeredID string
		if gated {
			spec.RegisterProcess = func(pid int, identity string) error {
				if registeredPID != 0 {
					return host.ErrInvalidSpec
				}
				if err := st.RecordProcess(runCtx, id, attempt.RunID, pid, identity); err != nil {
					return err
				}
				registeredPID, registeredID = pid, identity
				return runCtx.Err()
			}
		}
		var handle host.RunHandle
		var stream <-chan host.Event
		var startErr error
		if digestFile != "" {
			startErr = plan.record(runCtx, st, attempt, 0, "prepared", "")
		}
		if startErr == nil {
			handle, stream, startErr = durable.launch(adapter, spec)
		}
		if startErr != nil {
			runResult := store.RunResult{
				Outcome:  store.RunFailed,
				ExitCode: -1,
				Reason:   "host could not start: " + startErr.Error(),
			}
			// A gated launcher cannot have executed before registration.
			// Later failures retain the reservation until the charge is known.
			if gated && registeredPID == 0 {
				runResult.Native = &store.NativeResult{Cost: new(int64)}
			}
			m, finished, event, finishErr := st.FinishRun(ctx, id, attempt.RunID, runResult, time.Now())
			if finishErr != nil {
				return nil, storeError(finishErr)
			}
			result := hostRunResult(m, finished, event, ws, hostName, assignment, scenario, 0)
			return result, &codedError{code: ExitFailed, kind: "host_failed", err: startErr}
		}

		var (
			terminal     *host.Event
			obsErr       error
			protocolErr  error
			cancelled    bool
			observations int
		)
		switch {
		case handle.RunID != attempt.RunID || handle.Attempt != attempt.Attempt || handle.Host != hostName:
			protocolErr = fmt.Errorf("host returned handle %s/%d/%s, want %s/%d/%s",
				handle.Host, handle.Attempt, handle.RunID, hostName, attempt.Attempt, attempt.RunID)
		case gated && (registeredPID <= 0 || registeredPID != handle.PID || registeredID != handle.ProcessIdentity):
			protocolErr = errors.New("adapter returned an unregistered process")
		case stream == nil:
			protocolErr = errors.New("host returned a nil event stream")
		default:
			// Trust the adapter handle, never process fields in worker output.
			// In-process adapters may omit both fields.
			if !gated && (handle.PID != 0 || handle.ProcessIdentity != "") {
				obsErr = st.RecordProcess(ctx, id, attempt.RunID, handle.PID, handle.ProcessIdentity)
			}
			if obsErr == nil {
				terminal, obsErr, protocolErr, cancelled, observations = consumeHostStream(runCtx, adapter, handle, stream, st, id, attempt)
			}
		}
		if stopErr := adapter.Stop(handle); stopErr != nil && protocolErr == nil && obsErr == nil {
			protocolErr = fmt.Errorf("host stop: %w", stopErr)
		}

		runResult := storeResultFromHost(terminal, protocolErr, obsErr, cancelled)
		if digestFile != "" && runResult.Outcome == store.RunExited {
			opCtx, cancel := context.WithDeadline(runCtx, spec.Deadline)
			defer cancel()
			if err := plan.complete(opCtx, st, attempt, runResult); err != nil {
				runResult.Outcome, runResult.ExitCode, runResult.Reason = store.RunFailed, 1, err.Error()
			}
			observations += int(plan.sequence)
		}
		if durable.lease != nil {
			if e := durable.stage(st, adapter, spec, terminal, &runResult); e != nil && runResult.Outcome == store.RunExited {
				runResult.Outcome, runResult.ExitCode, runResult.Reason = store.RunFailed, 1, "native checkpoint unavailable"
			}
		}
		m, finished, event, err := st.FinishRun(ctx, id, attempt.RunID, runResult, time.Now())
		if err != nil {
			return nil, storeError(err)
		}
		result := hostRunResult(m, finished, event, ws, hostName, assignment, scenario, observations)
		if durable.lease != nil && finished.Outcome == store.RunExited {
			if e := durable.lease.Finish(); e != nil {
				return result, blockedTurn()
			}
		}
		if protocolErr != nil {
			return result, &codedError{code: ExitFailed, kind: "host_failed", err: protocolErr}
		}
		if obsErr != nil {
			return result, &codedError{code: ExitFailed, kind: "store", err: obsErr}
		}
		return result, runExitError(finished)
	})
}

func hostRunResult(m mission.Mission, finished store.Attempt, event mission.Event, ws workspace.Workspace, hostName, assignment, scenario string, observations int) map[string]any {
	return map[string]any{
		"mission":      m,
		"attempt":      finished,
		"event":        event,
		"outcome":      string(finished.Outcome),
		"workspace":    ws.Root,
		"revision":     ws.Revision,
		"host":         hostName,
		"assignment":   assignment,
		"scenario":     scenario,
		"observations": observations,
	}
}

// consumeHostStream validates the adapter stream contract, records native
// session identity, appends non-control observations to the store and returns
// the single terminal event. Cancellation calls Stop and drains a bounded
// amount of stream so the attempt can still be closed.
func consumeHostStream(ctx context.Context, adapter host.Host, handle host.RunHandle, stream <-chan host.Event, st store.Store, missionID string, attempt store.Attempt) (*host.Event, error, error, bool, int) {
	var (
		terminal     *host.Event
		obsErr       error
		protocolErr  error
		cancelled    bool
		observations int
		seenStarted  bool
	)
	fail := func(format string, args ...any) {
		if protocolErr == nil {
			protocolErr = fmt.Errorf(format, args...)
		}
	}
	recordSession := func(ev host.Event) {
		id, _ := ev.Payload["session_id"].(string)
		if id == "" {
			return
		}
		if err := st.RecordNativeSession(context.Background(), missionID, attempt.RunID, id); err != nil && obsErr == nil {
			obsErr = err
		}
	}
	process := func(ev host.Event) {
		if ev.MissionID != missionID || ev.RunID != handle.RunID || ev.Attempt != handle.Attempt {
			fail("event identity %s/%s/%d does not match run %s/%s/%d",
				ev.MissionID, ev.RunID, ev.Attempt, missionID, handle.RunID, handle.Attempt)
			return
		}
		recordSession(ev)
		switch ev.Type {
		case host.EventRunStarted:
			if seenStarted {
				fail("duplicate run.started event")
				return
			}
			if terminal != nil {
				fail("event after run.terminated")
			}
			seenStarted = true
		case host.EventRunTerminated:
			if !seenStarted {
				fail("run.terminated received before run.started")
			}
			if terminal != nil {
				fail("duplicate run.terminated event")
				return
			}
			if ev.Payload == nil {
				fail("run.terminated has no payload")
			} else if outcome, _ := ev.Payload["outcome"].(string); !host.ValidOutcome(outcome) {
				fail("run.terminated outcome %q is not canonical", outcome)
			}
			copy := ev
			terminal = &copy
		default:
			if !seenStarted {
				fail("observation %q received before run.started", ev.Type)
				return
			}
			if terminal != nil {
				fail("event %q received after run.terminated", ev.Type)
				return
			}
			_, appended, err := st.AppendObservation(context.Background(), missionID, store.Observation{
				HostEventID:  ev.EventID,
				HostSequence: ev.Sequence,
				RunID:        ev.RunID,
				Attempt:      ev.Attempt,
				Timestamp:    ev.Timestamp,
				Source:       ev.Source,
				Type:         ev.Type,
				Payload:      ev.Payload,
			})
			if err != nil {
				if obsErr == nil {
					obsErr = err
				}
				return
			}
			if appended {
				observations++
			}
		}
	}

	ctxDone := ctx.Done()
	var drainTimer *time.Timer
	var drainCh <-chan time.Time
	for {
		select {
		case ev, ok := <-stream:
			if !ok {
				goto closed
			}
			process(ev)
		case <-ctxDone:
			cancelled = true
			ctxDone = nil
			if err := adapter.Stop(handle); err != nil && protocolErr == nil && obsErr == nil {
				protocolErr = fmt.Errorf("host stop: %w", err)
			}
			drainTimer = time.NewTimer(10 * time.Second)
			drainCh = drainTimer.C
		case <-drainCh:
			fail("host event stream did not close after cancellation")
			goto done
		}
	}
closed:
	if drainTimer != nil {
		drainTimer.Stop()
	}
	if !seenStarted {
		fail("host event stream ended without run.started")
	}
	if terminal == nil {
		fail("host event stream ended without run.terminated")
	}
done:
	if drainTimer != nil {
		drainTimer.Stop()
	}
	return terminal, obsErr, protocolErr, cancelled, observations
}

var reservedTerminalKeys = map[string]bool{
	"outcome": true, "exit_code": true, "signal": true, "reason": true, "host": true,
}

func storeResultFromHost(terminal *host.Event, protocolErr, obsErr error, cancelled bool) store.RunResult {
	result := store.RunResult{}
	if terminal == nil || terminal.Payload == nil {
		result.Outcome = store.RunFailed
		result.ExitCode = -1
		switch {
		case cancelled:
			result.Outcome = store.RunCancelled
			result.ExitCode = 0
			result.Reason = "host run cancelled"
		case protocolErr != nil:
			result.Reason = "host protocol error: " + protocolErr.Error()
		case obsErr != nil:
			result.Reason = "host observation error: " + obsErr.Error()
		default:
			result.Reason = "host ended without a terminal event"
		}
		return result
	}

	payload := terminal.Payload
	hostOutcome, _ := payload["outcome"].(string)
	code := payloadInt(payload, "exit_code", 0)
	signal := payloadInt(payload, "signal", 0)
	if code < -1 || code > 255 {
		code = -1
	}
	if signal < 0 || signal > 64 {
		signal = 0
	}
	extra := make(map[string]any)
	for key, value := range payload {
		if reservedTerminalKeys[key] {
			continue
		}
		extra[key] = value
	}
	extra["host_outcome"] = hostOutcome
	result.Extra = extra

	switch hostOutcome {
	case host.OutcomeExited:
		if code == 0 && signal == 0 {
			result.Outcome = store.RunExited
		} else if signal > 0 {
			result.Outcome = store.RunSignaled
			result.ExitCode = -1
			result.Signal = signal
			result.Reason = fmt.Sprintf("host worker terminated by signal %d", signal)
		} else {
			result.Outcome = store.RunFailed
			result.ExitCode = nonzeroCode(code)
			result.Reason = fmt.Sprintf("host reported exited with code %d", code)
		}
	case host.OutcomeFailed:
		result.Outcome = store.RunFailed
		result.ExitCode = nonzeroCode(code)
		if signal > 0 {
			result.Signal = 0
			result.Reason = fmt.Sprintf("host reported failed after signal %d", signal)
		} else {
			result.Reason = fmt.Sprintf("host reported failed with code %d", code)
		}
	case host.OutcomeSignaled:
		if signal > 0 {
			result.Outcome = store.RunSignaled
			result.ExitCode = -1
			result.Signal = signal
			result.Reason = fmt.Sprintf("host worker terminated by signal %d", signal)
		} else {
			result.Outcome = store.RunFailed
			result.ExitCode = -1
			result.Reason = "host reported signaled without a signal"
		}
	case host.OutcomeTimedOut:
		result.Outcome = store.RunTimedOut
		result.ExitCode, result.Signal = normalizableStop(code, signal)
		result.Reason = "host worker timed out"
	case host.OutcomeCancelled:
		result.Outcome = store.RunCancelled
		result.ExitCode, result.Signal = normalizableStop(code, signal)
		result.Reason = "host worker cancelled"
	default:
		result.Outcome = store.RunFailed
		result.ExitCode = -1
		result.Reason = fmt.Sprintf("host reported unknown outcome %q", hostOutcome)
	}

	if protocolErr != nil {
		result.Outcome = store.RunFailed
		result.ExitCode = -1
		result.Signal = 0
		result.Reason = "host protocol error: " + protocolErr.Error()
	} else if obsErr != nil {
		result.Outcome = store.RunFailed
		result.ExitCode = -1
		result.Signal = 0
		result.Reason = "host observation error: " + obsErr.Error()
	} else if cancelled && result.Outcome == store.RunExited {
		// Cancellation was requested, but the host reported a clean exit
		// before Stop took effect. Keep the observed exit, not a synthetic
		// cancellation.
		return result
	}
	return result
}

func nonzeroCode(code int) int {
	if code == 0 {
		return -1
	}
	return code
}

func normalizableStop(code, signal int) (int, int) {
	if signal > 0 {
		return -1, signal
	}
	if code < 0 {
		return 0, 0
	}
	return code, 0
}

func payloadInt(payload map[string]any, key string, fallback int) int {
	value, ok := payload[key]
	if !ok || value == nil {
		return fallback
	}
	switch v := value.(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	}
	return fallback
}
