package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/coordination"
	"github.com/Y4NN777/7codagents-orch/internal/execution"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/mixed"
	"github.com/Y4NN777/7codagents-orch/internal/policy"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"github.com/Y4NN777/7codagents-orch/internal/workspace"
)

func finishControlled(parent context.Context, st store.Store, m mission.Mission, attempt store.Attempt, ws workspace.Workspace, session string, input store.HostWorkspace, plan *coordination.Plan) (any, error) {
	ctx, cancel := context.WithTimeout(parent, input.Request.Timeout)
	defer cancel()
	seq := 0
	emit := func(kind string, payload map[string]any) error {
		seq++
		_, added, err := st.AppendObservation(ctx, m.ID, store.Observation{
			HostEventID: fmt.Sprintf("%s-%d", attempt.Host, seq), HostSequence: int64(seq), RunID: attempt.RunID, Attempt: attempt.Attempt,
			Timestamp: time.Now(), Source: "host." + attempt.Host, Type: kind, Payload: payload,
		})
		if err == nil && !added {
			return errors.New("duplicate controller operation")
		}
		return err
	}
	run := func() error {
		p, err := policy.Load(m.Goal.Constraints)
		if err != nil || p == nil {
			return policy.ErrDenied
		}
		pid := os.Getpid()
		identity, err := execution.ProcessIdentity(pid)
		if err != nil {
			return err
		}
		if err := st.RecordProcess(ctx, m.ID, attempt.RunID, pid, identity); err != nil {
			return err
		}
		if plan != nil {
			return plan.Execute(ctx, ws.Root, func(e coordination.Event) error {
				payload := map[string]any{"task": e.Task, "assignment_id": attempt.RunID + "-" + e.Task, "output": e.Output, "graph": input.Request.Graph}
				if e.Digest != "" {
					payload["digest"] = "sha256:" + e.Digest
				}
				return emit("assignment."+e.Phase, payload)
			})
		}
		return mixed.Execute(ctx, *p, *input.Request, session, emit)
	}
	cause := run()
	outcome := store.RunResult{Outcome: store.RunExited}
	if cause != nil {
		outcome = store.RunResult{Outcome: store.RunFailed, ExitCode: 1, Reason: cause.Error()}
		if errors.Is(cause, context.DeadlineExceeded) {
			outcome.Outcome = store.RunTimedOut
		}
		if errors.Is(cause, context.Canceled) {
			outcome.Outcome = store.RunCancelled
		}
	}
	m, finished, event, err := st.FinishRun(context.Background(), m.ID, attempt.RunID, outcome, time.Now())
	if err != nil {
		return nil, storeError(err)
	}
	result := hostRunResult(m, finished, event, ws, attempt.Host, session, "", seq)
	if errors.Is(cause, policy.ErrDenied) {
		return result, storeError(cause)
	}
	return result, runExitError(finished)
}
