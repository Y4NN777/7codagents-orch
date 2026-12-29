package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

// Attempts returns every attempt of a mission ordered by attempt number.
func (s *DB) Attempts(ctx context.Context, missionID string) ([]store.Attempt, error) {
	if _, err := s.LoadMission(ctx, missionID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+attemptColumns+` FROM attempts WHERE mission_id = ? ORDER BY attempt`, missionID)
	if err != nil {
		return nil, err
	}
	return scanAttempts(rows)
}

// ListActiveAttempts returns the attempts that have no recorded end yet,
// across all missions, ordered by mission and attempt.
func (s *DB) ListActiveAttempts(ctx context.Context) ([]store.Attempt, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+attemptColumns+` FROM attempts WHERE ended_at = '' ORDER BY mission_id, attempt`)
	if err != nil {
		return nil, err
	}
	return scanAttempts(rows)
}

func scanAttempts(rows *sql.Rows) ([]store.Attempt, error) {
	defer rows.Close()
	var out []store.Attempt
	for rows.Next() {
		a, err := scanAttempt(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ReconcileAttempt declares an active attempt lost and moves its mission to
// Interrupted in one transaction, appending mission.transitioned and
// run.reconciled. A recorded process that is alive refuses with
// ErrAttemptAlive even when force is set. An attempt with no recorded process,
// no start identity, a nil check or an unknown liveness result refuses with
// ErrAttemptUnverifiable unless force is set on an unmanaged attempt.
// Managed turns require definitive death. A definitely dead process is
// reconciled without force. Refusals write nothing.
func (s *DB) ReconcileAttempt(ctx context.Context, missionID string, attemptNumber int, now time.Time, check func(pid int, identity string) store.Liveness, force bool) (mission.Mission, store.Attempt, mission.Event, error) {
	if attemptNumber < 1 {
		return mission.Mission{}, store.Attempt{}, mission.Event{}, fmt.Errorf("%w: attempt %d", store.ErrInvalidRun, attemptNumber)
	}
	var (
		m          mission.Mission
		attempt    store.Attempt
		reconciled mission.Event
	)
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		row := tx.QueryRowContext(ctx,
			`SELECT revision, state, reason, goal_json, created_at, updated_at
			 FROM missions WHERE mission_id = ?`, missionID)
		current, err := scanMission(missionID, row)
		if err != nil {
			return err
		}
		attempt, err = scanAttempt(tx.QueryRowContext(ctx,
			`SELECT `+attemptColumns+` FROM attempts WHERE mission_id = ? AND attempt = ?`,
			missionID, attemptNumber))
		if err != nil {
			return err
		}
		if !attempt.Active() {
			return fmt.Errorf("%w: %s attempt %d", store.ErrAttemptNotActive, missionID, attemptNumber)
		}
		// Only a gated attempt can prove a negative dispatch. RecordProcess
		// commits before the adapter releases its child, and cannot succeed
		// after this transaction closes the attempt.
		notStarted := false
		if attempt.PID == 0 && attempt.PIDStart == "" {
			var gatePID int
			var gateID string
			err := tx.QueryRowContext(ctx, `SELECT json_extract(e.payload_json,'$.exec_gate_pid'),json_extract(e.payload_json,'$.exec_gate_identity')
 FROM events e JOIN native_turns n USING(mission_id,attempt)
 WHERE e.mission_id=? AND e.attempt=? AND e.run_id=? AND e.source='controller' AND e.host_event_id=''
 AND e.type='run.started' AND json_extract(e.payload_json,'$.native_operation')=n.operation
 AND json_type(e.payload_json,'$.exec_gate_pid')='integer'
 AND json_type(e.payload_json,'$.exec_gate_identity')='text'`, missionID, attemptNumber, attempt.RunID).Scan(&gatePID, &gateID)
			if err != nil && err != sql.ErrNoRows {
				return err
			}
			if err == nil {
				if check == nil || gatePID <= 0 || gateID == "" {
					return store.ErrAttemptUnverifiable
				}
				switch check(gatePID, gateID) {
				case store.LivenessAlive:
					return store.ErrAttemptAlive
				case store.LivenessDead:
					notStarted = true
				default:
					return store.ErrAttemptUnverifiable
				}
			}
		}
		status := store.LivenessUnknown
		if attempt.PID > 0 && attempt.PIDStart != "" && check != nil {
			status = check(attempt.PID, attempt.PIDStart)
			switch status {
			case store.LivenessAlive, store.LivenessDead, store.LivenessUnknown:
			default:
				status = store.LivenessUnknown
			}
		}
		if notStarted {
			status = store.LivenessDead
			res, err := tx.ExecContext(ctx, `UPDATE native_turns SET charged=0 WHERE mission_id=? AND attempt=? AND charged IS NULL`, missionID, attemptNumber)
			if err := changed(res, err); err != nil {
				return err
			}
		}
		if status == store.LivenessAlive {
			return fmt.Errorf("%w: %s attempt %d pid %d",
				store.ErrAttemptAlive, missionID, attemptNumber, attempt.PID)
		}
		if status == store.LivenessUnknown && force {
			// A controller crash may precede recording the adapter handle. An
			// unobservable native process can still have effects and incur charges.
			var managed bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM native_turns WHERE mission_id=? AND attempt=?)`, missionID, attemptNumber).Scan(&managed); err != nil {
				return err
			}
			if managed {
				return fmt.Errorf("%w: managed attempt requires confirmed process exit", store.ErrAttemptUnverifiable)
			}
		}
		if status == store.LivenessUnknown && !force {
			return fmt.Errorf("%w: %s attempt %d pid %d",
				store.ErrAttemptUnverifiable, missionID, attemptNumber, attempt.PID)
		}
		at := now.UTC()
		reason := fmt.Sprintf("worker lost: %s attempt %d process %d liveness unverified", missionID, attemptNumber, attempt.PID)
		switch {
		case notStarted:
			reason = "controller exited before native process registration"
		case attempt.PID == 0:
			reason = fmt.Sprintf("worker lost: %s attempt %d recorded no process", missionID, attemptNumber)
		case status == store.LivenessDead:
			reason = fmt.Sprintf("worker lost: %s attempt %d process %d is gone", missionID, attemptNumber, attempt.PID)
		}
		current, _, err = transitionTx(ctx, tx, current, mission.Interrupted, reason, at)
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx,
			`UPDATE attempts SET outcome = ?, reason = ?, ended_at = ?
			 WHERE mission_id = ? AND attempt = ? AND ended_at = ''`,
			string(store.RunLost), reason, formatTime(at), missionID, attemptNumber)
		if err != nil {
			return err
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if affected != 1 {
			return fmt.Errorf("%w: %s attempt %d", store.ErrAttemptNotActive, missionID, attemptNumber)
		}
		attempt.Outcome = store.RunLost
		attempt.Reason = reason
		ended := at
		attempt.EndedAt = &ended
		seq, err := nextSequence(ctx, tx, missionID)
		if err != nil {
			return err
		}
		reconciled = makeEvent(missionID, seq, "run.reconciled", "", at, map[string]any{
			"outcome":  string(store.RunLost),
			"reason":   reason,
			"pid":      attempt.PID,
			"liveness": string(status),
			"forced":   force && status == store.LivenessUnknown,
		})
		if notStarted {
			reconciled.Payload["dispatch"] = "not_started"
			reconciled.Payload["liveness_subject"] = "controller"
		}
		reconciled.RunID = attempt.RunID
		reconciled.Attempt = attempt.Attempt
		if err := insertEvent(ctx, tx, reconciled); err != nil {
			return err
		}
		m = current
		return nil
	})
	if err != nil {
		return mission.Mission{}, store.Attempt{}, mission.Event{}, err
	}
	return m, attempt, reconciled, nil
}
