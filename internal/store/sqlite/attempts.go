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
// run.reconciled. While the recorded process is still alive it refuses with
// ErrAttemptAlive and writes nothing. A recorded PID that cannot be checked
// (missing callback or missing start identity) fails closed; an attempt that
// recorded no process has nothing to verify and is reconciled as lost.
func (s *DB) ReconcileAttempt(ctx context.Context, missionID string, attemptNumber int, now time.Time, alive func(pid int, identity string) bool) (mission.Mission, store.Attempt, mission.Event, error) {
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
		if attempt.PID > 0 {
			if alive == nil || attempt.PIDStart == "" {
				return fmt.Errorf("%w: %s attempt %d pid %d cannot be verified",
					store.ErrAttemptAlive, missionID, attemptNumber, attempt.PID)
			}
			if alive(attempt.PID, attempt.PIDStart) {
				return fmt.Errorf("%w: %s attempt %d pid %d",
					store.ErrAttemptAlive, missionID, attemptNumber, attempt.PID)
			}
		}
		at := now.UTC()
		reason := fmt.Sprintf("worker lost: %s attempt %d process %d is gone", missionID, attemptNumber, attempt.PID)
		if attempt.PID == 0 {
			reason = fmt.Sprintf("worker lost: %s attempt %d recorded no process", missionID, attemptNumber)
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
			"outcome": string(store.RunLost),
			"reason":  reason,
			"pid":     attempt.PID,
		})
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
