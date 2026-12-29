package cli

import (
	"context"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/continuity"
	"github.com/Y4NN777/7codagents-orch/internal/execution"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"github.com/Y4NN777/7codagents-orch/internal/workspace"
)

// recoverStaged joins the encrypted success snapshot to the specific
// SQLite turn, host result and current artifact. It never starts an agent.
func recoverStaged(st store.Store, id string, number int, dir string) (any, error) {
	ctx := context.Background()
	attempts, err := st.Attempts(ctx, id)
	if err != nil {
		return nil, storeError(err)
	}
	turns, err := st.NativeTurns(ctx, id)
	if err != nil {
		return nil, storeError(err)
	}
	if len(attempts) == 0 || len(turns) == 0 {
		return nil, blockedTurn()
	}
	a, n := attempts[len(attempts)-1], turns[len(turns)-1]
	if a.Attempt != number || n.RunID != a.RunID || n.Generation != len(turns)-1 || n.Session == "" || n.Host != a.Host || a.Workspace != n.Workspace {
		return nil, blockedTurn()
	}
	if a.Active() && execution.CheckLiveness(a.PID, a.PIDStart) != execution.LivenessDead {
		return nil, blockedTurn()
	}
	artifact, err := workspace.ArtifactDigest(a.Workspace)
	if err != nil {
		return nil, blockedTurn()
	}
	key := continuity.Key{Provider: n.Host, Mission: id, Assignment: n.Assignment, Workspace: a.Workspace, Model: n.Model}
	l, err := continuity.OpenStaged(dir, key, n.Generation+1, artifact, n.Operation)
	if err != nil {
		return nil, blockedTurn()
	}
	defer l.Close()
	if l.Previous.Session != n.Session || string(l.Previous.Context) != a.RunID {
		return nil, blockedTurn()
	}
	m, err := st.LoadMission(ctx, id)
	if err != nil {
		return nil, storeError(err)
	}
	events, err := st.Events(ctx, id, 0)
	if err != nil {
		return nil, storeError(err)
	}
	source := map[string]string{"codex": "host.codex", "claude-code": "host.claude"}[a.Host]
	var cost *int64
	results := 0
	for _, ev := range events {
		if ev.RunID != a.RunID || ev.Type != "run.result" {
			continue
		}
		if ev.Attempt != number || ev.Source != source {
			return nil, blockedTurn()
		}
		results++
		cost = nativeCost(a.Host, n.Model, ev.Payload)
	}
	if results != 1 {
		return nil, blockedTurn()
	}
	if a.Active() {
		if m.State != mission.Running {
			return nil, blockedTurn()
		}
		r := store.RunResult{Outcome: store.RunExited, Reason: "recovered staged native result", Native: &store.NativeResult{Artifact: artifact, Cost: cost}}
		if _, _, _, err := st.FinishRun(ctx, id, a.RunID, r, time.Now()); err != nil {
			return nil, storeError(err)
		}
	} else if m.State != mission.Verifying || a.Outcome != store.RunExited || n.Artifact != artifact || (cost == nil) != (n.Cost == nil) || cost != nil && *cost != *n.Cost {
		return nil, blockedTurn()
	}
	if err := l.Finish(); err != nil {
		return nil, blockedTurn()
	}
	return map[string]any{"mission_id": id, "run_id": a.RunID, "attempt": number, "outcome": store.RunExited, "recovered": true, "finished_attempt": a.Active()}, nil
}
