package cli

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/mixed"
	"github.com/Y4NN777/7codagents-orch/internal/policy"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

type nativePlan struct {
	file, assignment, provider string
	grants                     [2]string
	sequence                   int64
}

func (p *nativePlan) authorize(m mission.Mission, r *policy.Request) error {
	profile, err := policy.Load(m.Goal.Constraints)
	if err != nil || profile == nil || r == nil {
		return policy.ErrDenied
	}
	if err := mixed.ValidateChain([]string{m.ID, p.assignment}); err != nil {
		return err
	}
	for i, action := range []string{policy.Delegate, policy.Invoke} {
		q := *r
		q.Actor, q.Action, q.Authorization = policy.Controller, action, ""
		if i == 1 {
			q.Resource = "file.digest"
		}
		d := profile.Decide(q)
		if d.Effect != policy.Allow {
			return policy.ErrDenied
		}
		p.grants[i] = d.Digest
	}
	return nil
}
func (p *nativePlan) record(ctx context.Context, st store.Store, a store.Attempt, i int, phase, digest string) error {
	p.sequence++
	mode, resource, action := "A", p.provider, policy.Delegate
	if i == 1 {
		mode, resource, action = "B", "file.digest", policy.Invoke
	}
	payload := map[string]any{"version": 1, "operation_id": a.RunID + "-" + mode, "assignment": p.assignment, "mode": mode, "action": action, "resource": resource, "policy_digest": p.grants[i]}
	if i == 1 {
		payload["file"] = p.file
	}
	if digest != "" {
		payload["digest"] = digest
	}
	_, added, err := st.AppendObservation(ctx, a.MissionID, store.Observation{HostEventID: fmt.Sprintf("controller-mixed-%d", p.sequence), HostSequence: p.sequence, RunID: a.RunID, Attempt: a.Attempt, Timestamp: time.Now(), Source: "controller.mixed", Type: "operation." + phase, Payload: payload})
	if err == nil && !added {
		return errors.New("duplicate operation")
	}
	return err
}
func (p *nativePlan) complete(ctx context.Context, st store.Store, a store.Attempt, result store.RunResult) error {
	if result.Extra["result"] != "success" {
		return errors.New("missing successful native result")
	}
	if err := p.record(ctx, st, a, 0, "completed", ""); err != nil {
		return err
	}
	if err := p.record(ctx, st, a, 1, "prepared", ""); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	digest, err := mixed.Digest(a.Workspace, p.file)
	if err != nil {
		return err
	}
	return p.record(ctx, st, a, 1, "completed", digest)
}
