package cli

import (
	"context"

	"github.com/Y4NN777/7codagents-orch/internal/store"
	"github.com/Y4NN777/7codagents-orch/internal/workspace"
)

// Project the journal without exposing worker streams, paths or session tokens.
// Content equality is independent of approval and never authorizes an action.
func missionTrace(open storeOpener, args []string) (any, error) {
	fs := newFlagSet("mission trace")
	id := fs.String("id", "", "mission identifier")
	if err := parseFlags(fs, args); err != nil {
		return nil, err
	}
	if *id == "" {
		return nil, usagef("mission trace requires --id")
	}
	return withStore(open, func(st store.Store) (any, error) { return traceData(st, id) })
}
func traceData(st store.Store, id *string) (map[string]any, error) {
	ctx := context.Background()
	events, err := st.Events(ctx, *id, 0)
	if err != nil {
		return nil, storeError(err)
	}
	m, err := st.LoadMission(ctx, *id)
	if err != nil {
		return nil, storeError(err)
	}
	tasks, deps, err := st.Tasks(ctx, *id)
	if err != nil {
		return nil, storeError(err)
	}
	attempts, err := st.Attempts(ctx, *id)
	if err != nil {
		return nil, storeError(err)
	}
	runs := map[string]store.Attempt{}
	for _, a := range attempts {
		runs[a.RunID] = a
	}
	assignments, receipts := []map[string]any{}, []map[string]any{}
	digests := map[string]string{}
	var cursor int64
	for _, e := range events {
		cursor = e.Sequence
		a, ok := runs[e.RunID]
		if !ok || a.Attempt != e.Attempt {
			continue
		}
		if e.Source == "host.batch" && a.Host == "batch" && e.Type == "assignment.verified" {
			assignments = append(assignments, map[string]any{"run_id": e.RunID, "event_id": e.EventID, "task_id": e.Payload["task"], "output": e.Payload["output"], "digest": e.Payload["digest"]})
		}
		if e.Source != "controller" || e.Type != "verification.completed" {
			continue
		}
		r, _ := e.Payload["receipt"].(map[string]any)
		artifact, _ := r["artifact"].(map[string]any)
		digest, _ := artifact["digest"].(string)
		if r["receipt_id"] != e.EventID || artifact["artifact_id"] != e.RunID || digest == "" {
			return nil, storeError(store.ErrVerification)
		}
		current, seen := digests[e.RunID]
		if !seen {
			current, _ = workspace.ArtifactDigest(a.Workspace)
			digests[e.RunID] = current
		}
		status := "unavailable"
		if current != "" {
			status = "stale"
			if current == digest {
				status = "matching"
			}
		}
		receipts = append(receipts, map[string]any{"run_id": e.RunID, "receipt_id": e.EventID, "artifact": artifact, "content": status, "criteria": r["criteria"], "decision": r["decision"]})
	}
	more, err := st.Events(ctx, *id, cursor)
	if err != nil {
		return nil, storeError(err)
	}
	if len(more) > 0 {
		return nil, storeError(store.ErrStaleRevision)
	}
	return map[string]any{"mission": m, "tasks": tasks, "dependencies": deps, "assignments": assignments, "receipts": receipts, "sequence": cursor}, nil
}
