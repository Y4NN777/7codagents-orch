package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/policy"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"github.com/Y4NN777/7codagents-orch/internal/verification"
	"github.com/Y4NN777/7codagents-orch/internal/workspace"
)

// Only a completed worker attempt and its immediately following checks
// can authorize this revision. Generic state transitions cannot stand in
// for the worker, and any later journal change invalidates an approval.
func verificationState(ctx context.Context, tx *sql.Tx, id string, revision int64, action string) (mission.Mission, store.Attempt, mission.Event, error) {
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
	if err = checkRedirect(ctx, tx, id, 0, "", store.HostWorkspace{}); err != nil {
		return m, a, last, err
	}
	a, err = scanAttempt(tx.QueryRowContext(ctx, `SELECT `+attemptColumns+` FROM attempts WHERE mission_id=? ORDER BY attempt DESC LIMIT 1`, id))
	if err == sql.ErrNoRows {
		return m, a, last, store.ErrVerification
	}
	if err != nil {
		return m, a, last, err
	}
	p, err := policy.Load(m.Goal.Constraints)
	if err != nil {
		return m, a, last, err
	}
	if p != nil {
		resource := a.Host
		if resource == "" {
			resource = "local"
		}
		d := p.Decide(policy.Request{Actor: policy.Operator, Action: action, Resource: resource, Mission: id, Revision: revision, Workspace: a.Workspace, Attempt: a.Attempt})
		if d.Effect != policy.Allow {
			return m, a, last, policy.ErrDenied
		}
	}
	var source, hostID string
	err = tx.QueryRowContext(ctx, `SELECT event_id,sequence,type,run_id,attempt,source,host_event_id FROM events WHERE mission_id=? ORDER BY sequence DESC LIMIT 1`, id).Scan(&last.EventID, &last.Sequence, &last.Type, &last.RunID, &last.Attempt, &source, &hostID)
	if err != nil {
		return m, a, last, err
	}
	if a.Active() || a.Outcome != store.RunExited || last.RunID != a.RunID || last.Attempt != a.Attempt || source != "controller" || hostID != "" || (last.Type != "run.terminated" && last.Type != "verification.completed") {
		return m, a, last, store.ErrVerification
	}
	return m, a, last, nil
}

// Select policy from the controller's durable attempt and run.started event.
// Provider observations and workspace files cannot select the trusted profile.
func verificationProfile(ctx context.Context, tx *sql.Tx, a store.Attempt, m mission.Mission) (verification.Profile, error) {
	switch a.Host {
	case "", "fake", "mixed":
		p, err := policy.Load(m.Goal.Constraints)
		if err != nil {
			return verification.Profile{}, err
		}
		if p == nil || (!p.RequireIsolation && !p.NoNetwork) {
			return verification.Profile{}, nil
		}
		fallthrough
	case "codex", "claude-code", "batch":
		var base workspace.Artifact
		err := tx.QueryRowContext(ctx, `SELECT coalesce(json_extract(payload_json,'$.base_revision'),''),coalesce(json_extract(payload_json,'$.base_digest'),'')
 FROM events WHERE mission_id=? AND run_id=? AND attempt=? AND type='run.started'
 AND host_event_id='' AND source='controller'`, a.MissionID, a.RunID, a.Attempt).Scan(&base.Revision, &base.Digest)
		if err != nil || base.Revision == "" || base.Digest == "" {
			return verification.Profile{}, fmt.Errorf("%w: missing isolated input baseline", store.ErrVerification)
		}
		return verification.Native(base), nil
	default:
		return verification.Profile{}, fmt.Errorf("%w: unknown verification profile", store.ErrVerification)
	}
}

// Verify runs the checks outside the write transaction. Revalidate the
// revision and journal cursor before publishing the receipt.
func (s *DB) Verify(ctx context.Context, id string, revision int64) (mission.Event, error) {
	var m mission.Mission
	var a store.Attempt
	var last, event mission.Event
	var profile verification.Profile
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		var err error
		m, a, last, err = verificationState(ctx, tx, id, revision, policy.Verify)
		if err == nil {
			profile, err = verificationProfile(ctx, tx, a, m)
		}
		return err
	})
	if err != nil {
		return event, err
	}
	report, err := profile.Run(ctx, a.Workspace, m.Goal)
	if err != nil {
		return event, fmt.Errorf("%w: %v", store.ErrVerification, err)
	}
	err = inTx(ctx, s.db, func(tx *sql.Tx) error {
		_, _, current, err := verificationState(ctx, tx, id, revision, policy.Verify)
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
			"verifier":     map[string]any{"identity": profile.Identity(), "run_id": event.EventID},
			"verification": map[string]any{"started_at": report.Started, "finished_at": report.Finished, "input_digest": report.Artifact.Digest},
			"criteria":     report.Criteria, "decision": report.Decision,
		}
		event.Payload = map[string]any{"revision": revision, "receipt": receipt}
		return insertEvent(ctx, tx, event)
	})
	return event, err
}

// checkedReceipt is always called inside the caller's transaction. A
// successful preview never substitutes for revalidation during approval.
func checkedReceipt(ctx context.Context, tx *sql.Tx, id string, revision int64, receiptID string) (mission.Mission, map[string]any, error) {
	m, a, last, err := verificationState(ctx, tx, id, revision, policy.Review)
	if err != nil {
		return mission.Mission{}, nil, err
	}
	if last.Type != "verification.completed" || last.EventID != receiptID {
		return mission.Mission{}, nil, store.ErrVerification
	}
	var raw string
	if err := tx.QueryRowContext(ctx, "SELECT payload_json FROM events WHERE event_id=?", receiptID).Scan(&raw); err != nil {
		return mission.Mission{}, nil, err
	}
	var evidence struct {
		Revision int64 `json:"revision"`
		Receipt  struct {
			ID       string `json:"receipt_id"`
			Decision string `json:"decision"`
			Verifier struct {
				Identity string `json:"identity"`
				Run      string `json:"run_id"`
			} `json:"verifier"`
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
		return mission.Mission{}, nil, store.ErrVerification
	}
	r := evidence.Receipt
	if evidence.Revision != revision || r.ID != receiptID || r.Decision != "READY" || r.Artifact.Run != a.RunID || len(r.Criteria) != len(m.Goal.Criteria) || len(r.Criteria) == 0 {
		return mission.Mission{}, nil, store.ErrVerification
	}
	for i, c := range r.Criteria {
		if c.ID != m.Goal.Criteria[i].ID || c.Status != "passed" || c.Evidence == "" {
			return mission.Mission{}, nil, store.ErrVerification
		}
	}
	profile, err := verificationProfile(ctx, tx, a, m)
	if err != nil {
		return mission.Mission{}, nil, err
	}
	if r.Verifier.Identity != profile.Identity() || r.Verifier.Run != receiptID {
		return mission.Mission{}, nil, store.ErrVerification
	}
	actual, err := profile.Fingerprint(a.Workspace)
	if err != nil || actual.Dirty != r.Artifact.Dirty || actual.Digest != r.Artifact.Digest || actual.Revision != r.Artifact.Revision {
		return mission.Mission{}, nil, fmt.Errorf("%w: artifact changed or unavailable", store.ErrVerification)
	}

	var payload struct {
		Receipt map[string]any `json:"receipt"`
	}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return mission.Mission{}, nil, store.ErrVerification
	}
	return m, payload.Receipt, nil
}

func (s *DB) Readiness(ctx context.Context, id string, revision int64, receiptID string) (map[string]any, error) {
	var receipt map[string]any
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		var err error
		_, receipt, err = checkedReceipt(ctx, tx, id, revision, receiptID)
		return err
	})
	return receipt, err
}

func (s *DB) Approve(ctx context.Context, id string, revision int64, receiptID string) (mission.Mission, mission.Event, error) {
	var approved mission.Mission
	var event mission.Event
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		m, _, err := checkedReceipt(ctx, tx, id, revision, receiptID)
		if err != nil {
			return err
		}
		approved, event, err = transitionTx(ctx, tx, m, mission.Succeeded, "approved receipt "+receiptID, time.Now())
		return err
	})
	return approved, event, err
}
