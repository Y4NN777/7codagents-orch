package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"github.com/Y4NN777/7codagents-orch/internal/verification"
	"github.com/Y4NN777/7codagents-orch/internal/workspace"
)

// Only a completed worker attempt and its immediately following checks
// can authorize this revision. Generic state transitions cannot stand in
// for the worker, and any later journal change invalidates an approval.
func verificationState(ctx context.Context, tx *sql.Tx, id string, revision int64) (mission.Mission, store.Attempt, mission.Event, error) {
	var a store.Attempt
	var last mission.Event
	m, err := scanMission(id, tx.QueryRowContext(ctx, `SELECT revision,state,reason,goal_json,created_at,updated_at FROM missions WHERE mission_id=?`, id))
	if err != nil {
		return m, a, last, err
	}
	if m.Revision != revision {
		return m, a, last, store.ErrStaleRevision
	}
	if m.State != mission.Verifying {
		return m, a, last, store.ErrMissionState
	}
	a, err = scanAttempt(tx.QueryRowContext(ctx, `SELECT `+attemptColumns+` FROM attempts WHERE mission_id=? ORDER BY attempt DESC LIMIT 1`, id))
	if err == sql.ErrNoRows {
		return m, a, last, store.ErrVerification
	}
	if err != nil {
		return m, a, last, err
	}
	var source, hostID string
	err = tx.QueryRowContext(ctx, `SELECT event_id,sequence,type,run_id,attempt,source,host_event_id FROM events WHERE mission_id=? ORDER BY sequence DESC LIMIT 1`, id).Scan(&last.EventID, &last.Sequence, &last.Type, &last.RunID, &last.Attempt, &source, &hostID)
	if err != nil {
		return m, a, last, err
	}
	if a.Host != "" && a.Host != "fake" {
		return m, a, last, fmt.Errorf("%w: only trusted local and fake attempts may run local checks", store.ErrVerification)
	}
	if a.Active() || a.Outcome != store.RunExited || last.RunID != a.RunID || last.Attempt != a.Attempt || source != "controller" || hostID != "" || (last.Type != "run.terminated" && last.Type != "verification.completed") {
		return m, a, last, store.ErrVerification
	}
	return m, a, last, nil
}

// Verify runs the checks outside the write transaction. Revalidate the
// revision and journal cursor before publishing the receipt.
func (s *DB) Verify(ctx context.Context, id string, revision int64) (mission.Event, error) {
	var m mission.Mission
	var a store.Attempt
	var last, event mission.Event
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		var err error
		m, a, last, err = verificationState(ctx, tx, id, revision)
		return err
	})
	if err != nil {
		return event, err
	}
	report, err := verification.Run(ctx, a.Workspace, m.Goal)
	if err != nil {
		return event, fmt.Errorf("%w: %v", store.ErrVerification, err)
	}
	err = inTx(ctx, s.db, func(tx *sql.Tx) error {
		_, _, current, err := verificationState(ctx, tx, id, revision)
		if err != nil {
			return err
		}
		if current.EventID != last.EventID {
			return store.ErrStaleRevision
		}
		event = makeEvent(id, last.Sequence+1, "verification.completed", "", report.Finished, nil)
		event.RunID, event.Attempt = a.RunID, a.Attempt
		receipt := map[string]any{
			"schema_version": "1", "receipt_id": event.EventID,
			"artifact":     map[string]any{"artifact_id": a.RunID, "git_revision": report.Artifact.Revision, "digest": report.Artifact.Digest, "dirty": report.Artifact.Dirty},
			"verifier":     map[string]any{"identity": "orch/local-bash-v1", "run_id": event.EventID},
			"verification": map[string]any{"started_at": report.Started, "finished_at": report.Finished, "input_digest": report.Artifact.Digest},
			"criteria":     report.Criteria, "decision": report.Decision,
		}
		event.Payload = map[string]any{"revision": revision, "receipt": receipt}
		return insertEvent(ctx, tx, event)
	})
	return event, err
}

func (s *DB) Approve(ctx context.Context, id string, revision int64, receiptID string) (mission.Mission, mission.Event, error) {
	var approved mission.Mission
	var event mission.Event
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		m, a, last, err := verificationState(ctx, tx, id, revision)
		if err != nil {
			return err
		}
		if last.Type != "verification.completed" || last.EventID != receiptID {
			return store.ErrVerification
		}
		var raw string
		if err := tx.QueryRowContext(ctx, "SELECT payload_json FROM events WHERE event_id=?", receiptID).Scan(&raw); err != nil {
			return err
		}
		var evidence struct {
			Revision int64 `json:"revision"`
			Receipt  struct {
				ID       string `json:"receipt_id"`
				Decision string `json:"decision"`
				Artifact struct {
					Run      string `json:"artifact_id"`
					Dirty    bool   `json:"dirty"`
					Digest   string `json:"digest"`
					Revision string `json:"git_revision"`
				} `json:"artifact"`
				Criteria []verification.Result `json:"criteria"`
			} `json:"receipt"`
		}
		if err := json.Unmarshal([]byte(raw), &evidence); err != nil {
			return store.ErrVerification
		}
		r := evidence.Receipt
		if evidence.Revision != revision || r.ID != receiptID || r.Decision != "READY" || r.Artifact.Run != a.RunID || len(r.Criteria) != len(m.Goal.Criteria) || len(r.Criteria) == 0 {
			return store.ErrVerification
		}
		for i, c := range r.Criteria {
			if c.ID != m.Goal.Criteria[i].ID || c.Status != "passed" || c.Evidence == "" {
				return store.ErrVerification
			}
		}
		actual, err := workspace.Fingerprint(a.Workspace)
		if err != nil || actual.Dirty != r.Artifact.Dirty || actual.Digest != r.Artifact.Digest || actual.Revision != r.Artifact.Revision {
			return fmt.Errorf("%w: artifact changed or unavailable", store.ErrVerification)
		}
		approved, event, err = transitionTx(ctx, tx, m, mission.Succeeded, "approved receipt "+receiptID, time.Now())
		return err
	})
	return approved, event, err
}
