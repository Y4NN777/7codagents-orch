package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

// transitionTx applies one mission state change, guarded by the revision of
// the current record, and appends its mission.transitioned event.
func transitionTx(ctx context.Context, tx *sql.Tx, current mission.Mission, to mission.State, reason string, at time.Time) (mission.Mission, mission.Event, error) {
	reason = strings.TrimSpace(reason)
	if !mission.CanTransition(current.State, to) {
		return mission.Mission{}, mission.Event{}, fmt.Errorf("%w: %s → %s", store.ErrInvalidTransition, current.State, to)
	}
	if mission.RequiresReason(to) && reason == "" {
		return mission.Mission{}, mission.Event{}, fmt.Errorf("%w: entering %s", store.ErrReasonRequired, to)
	}
	at = at.UTC()
	newRev := current.Revision + 1
	res, err := tx.ExecContext(ctx,
		`UPDATE missions SET state = ?, reason = ?, revision = ?, updated_at = ?
		 WHERE mission_id = ? AND revision = ?`,
		string(to), reason, newRev, formatTime(at), current.ID, current.Revision)
	if err != nil {
		return mission.Mission{}, mission.Event{}, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return mission.Mission{}, mission.Event{}, err
	}
	if affected != 1 {
		return mission.Mission{}, mission.Event{}, fmt.Errorf("%w: mission %q changed during the transition", store.ErrStaleRevision, current.ID)
	}
	seq, err := nextSequence(ctx, tx, current.ID)
	if err != nil {
		return mission.Mission{}, mission.Event{}, err
	}
	event := makeEvent(current.ID, seq, "mission.transitioned", "", at, map[string]any{
		"from":     string(current.State),
		"to":       string(to),
		"revision": newRev,
		"reason":   reason,
	})
	if err := insertEvent(ctx, tx, event); err != nil {
		return mission.Mission{}, mission.Event{}, err
	}
	current.State = to
	current.Reason = reason
	current.Revision = newRev
	current.UpdatedAt = at
	return current, event, nil
}

// BeginRun moves the mission to Running, opens the next attempt and appends
// its mission.transitioned and run.started events in one transaction. Nothing
// is written when the revision is stale or the transition is refused.
func (s *DB) BeginRun(ctx context.Context, missionID string, expectRevision int64, workspace string, argv []string, now time.Time) (mission.Mission, store.Attempt, mission.Event, error) {
	workspace = strings.TrimSpace(workspace)
	if workspace == "" {
		return mission.Mission{}, store.Attempt{}, mission.Event{}, fmt.Errorf("%w: empty workspace", store.ErrInvalidRun)
	}
	if len(argv) == 0 || strings.TrimSpace(argv[0]) == "" {
		return mission.Mission{}, store.Attempt{}, mission.Event{}, fmt.Errorf("%w: empty argv", store.ErrInvalidRun)
	}
	argvCopy := append([]string(nil), argv...)
	argvJSON, err := json.Marshal(argvCopy)
	if err != nil {
		return mission.Mission{}, store.Attempt{}, mission.Event{}, err
	}

	var (
		m       mission.Mission
		attempt store.Attempt
		started mission.Event
	)
	err = inTx(ctx, s.db, func(tx *sql.Tx) error {
		row := tx.QueryRowContext(ctx,
			`SELECT revision, state, reason, goal_json, created_at, updated_at
			 FROM missions WHERE mission_id = ?`, missionID)
		current, err := scanMission(missionID, row)
		if err != nil {
			return err
		}
		if current.Revision != expectRevision {
			return fmt.Errorf("%w: mission %q is at revision %d, expected %d",
				store.ErrStaleRevision, missionID, current.Revision, expectRevision)
		}
		at := now.UTC()
		current, _, err = transitionTx(ctx, tx, current, mission.Running, "", at)
		if err != nil {
			return err
		}
		var next int
		if err := tx.QueryRowContext(ctx,
			`SELECT COALESCE(MAX(attempt), 0) + 1 FROM attempts WHERE mission_id = ?`, missionID).Scan(&next); err != nil {
			return err
		}
		runID := fmt.Sprintf("%s-run-%d", missionID, next)
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO attempts(mission_id, attempt, run_id, workspace, argv_json, started_at)
			 VALUES (?, ?, ?, ?, ?, ?)`,
			missionID, next, runID, workspace, string(argvJSON), formatTime(at)); err != nil {
			return fmt.Errorf("insert attempt: %w", err)
		}
		seq, err := nextSequence(ctx, tx, missionID)
		if err != nil {
			return err
		}
		started = makeEvent(missionID, seq, "run.started", "", at, map[string]any{
			"workspace": workspace,
			"argv":      argvCopy,
		})
		started.RunID = runID
		started.Attempt = next
		if err := insertEvent(ctx, tx, started); err != nil {
			return err
		}
		attempt = store.Attempt{
			MissionID: missionID,
			Attempt:   next,
			RunID:     runID,
			Workspace: workspace,
			Argv:      argvCopy,
			StartedAt: at,
		}
		m = current
		return nil
	})
	if err != nil {
		return mission.Mission{}, store.Attempt{}, mission.Event{}, err
	}
	return m, attempt, started, nil
}

// RecordProcess stores the process identity of an active attempt so a later
// reconciliation can tell whether the worker is still the one that was started.
// It appends no event: run.started already carries run_id and attempt.
func (s *DB) RecordProcess(ctx context.Context, missionID, runID string, pid int, pidStart string) error {
	pidStart = strings.TrimSpace(pidStart)
	if pid <= 0 || pidStart == "" {
		return fmt.Errorf("%w: pid and start identity are required", store.ErrInvalidRun)
	}
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`UPDATE attempts SET pid = ?, pid_start = ?
			 WHERE mission_id = ? AND run_id = ? AND ended_at = ''`,
			pid, pidStart, missionID, runID)
		if err != nil {
			return err
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if affected == 1 {
			return nil
		}
		var exists int
		err = tx.QueryRowContext(ctx,
			`SELECT 1 FROM attempts WHERE mission_id = ? AND run_id = ?`, missionID, runID).Scan(&exists)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: %q", store.ErrAttemptNotFound, runID)
		}
		if err != nil {
			return err
		}
		return fmt.Errorf("%w: %q", store.ErrAttemptNotActive, runID)
	})
}

const attemptColumns = `mission_id, attempt, run_id, workspace, argv_json, pid, pid_start,
	outcome, exit_code, signal, reason, started_at, ended_at`

func scanAttempt(row rowScanner) (store.Attempt, error) {
	var (
		a                  store.Attempt
		argvJSON, outcome  string
		startedAt, endedAt string
	)
	if err := row.Scan(&a.MissionID, &a.Attempt, &a.RunID, &a.Workspace, &argvJSON,
		&a.PID, &a.PIDStart, &outcome, &a.ExitCode, &a.Signal, &a.Reason,
		&startedAt, &endedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return store.Attempt{}, store.ErrAttemptNotFound
		}
		return store.Attempt{}, err
	}
	if err := json.Unmarshal([]byte(argvJSON), &a.Argv); err != nil {
		return store.Attempt{}, fmt.Errorf("attempt %s argv: %w", a.RunID, err)
	}
	a.Outcome = store.RunOutcome(outcome)
	if a.Outcome != "" && !a.Outcome.Valid() {
		return store.Attempt{}, fmt.Errorf("attempt %s: unknown outcome %q", a.RunID, outcome)
	}
	started, err := parseTime(startedAt)
	if err != nil {
		return store.Attempt{}, err
	}
	a.StartedAt = started
	if endedAt != "" {
		ended, err := parseTime(endedAt)
		if err != nil {
			return store.Attempt{}, err
		}
		a.EndedAt = &ended
	}
	return a, nil
}

// FinishRun records the observed end of the active attempt, moves the mission
// to the state its outcome implies and appends the events in one transaction.
// A run that is not active, or a mission that cannot move to that state, is
// refused without writing anything. RunLost is not accepted here: only
// reconciliation can declare a worker lost.
func (s *DB) FinishRun(ctx context.Context, missionID, runID string, result store.RunResult, now time.Time) (mission.Mission, store.Attempt, mission.Event, error) {
	if !result.Outcome.Valid() || result.Outcome == store.RunLost {
		return mission.Mission{}, store.Attempt{}, mission.Event{}, fmt.Errorf("%w: outcome %q cannot finish a run", store.ErrInvalidRun, result.Outcome)
	}
	target, ok := store.MissionStateFor(result.Outcome)
	if !ok {
		return mission.Mission{}, store.Attempt{}, mission.Event{}, fmt.Errorf("%w: outcome %q", store.ErrInvalidRun, result.Outcome)
	}
	var (
		m          mission.Mission
		attempt    store.Attempt
		terminated mission.Event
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
			`SELECT `+attemptColumns+` FROM attempts WHERE mission_id = ? AND run_id = ?`,
			missionID, runID))
		if err != nil {
			return err
		}
		if !attempt.Active() {
			return fmt.Errorf("%w: %q", store.ErrAttemptNotActive, runID)
		}
		at := now.UTC()
		reason := strings.TrimSpace(result.Reason)
		if reason == "" && mission.RequiresReason(target) {
			reason = fmt.Sprintf("run %s ended %s", runID, result.Outcome)
		}
		current, _, err = transitionTx(ctx, tx, current, target, reason, at)
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx,
			`UPDATE attempts SET outcome = ?, exit_code = ?, signal = ?, reason = ?, ended_at = ?
			 WHERE mission_id = ? AND attempt = ? AND ended_at = ''`,
			string(result.Outcome), result.ExitCode, result.Signal, reason, formatTime(at),
			missionID, attempt.Attempt)
		if err != nil {
			return err
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if affected != 1 {
			return fmt.Errorf("%w: %q", store.ErrAttemptNotActive, runID)
		}
		attempt.Outcome = result.Outcome
		attempt.ExitCode = result.ExitCode
		attempt.Signal = result.Signal
		attempt.Reason = reason
		ended := at
		attempt.EndedAt = &ended
		seq, err := nextSequence(ctx, tx, missionID)
		if err != nil {
			return err
		}
		terminated = makeEvent(missionID, seq, "run.terminated", "", at, map[string]any{
			"outcome":   string(result.Outcome),
			"exit_code": result.ExitCode,
			"signal":    result.Signal,
			"reason":    reason,
		})
		terminated.RunID = runID
		terminated.Attempt = attempt.Attempt
		if err := insertEvent(ctx, tx, terminated); err != nil {
			return err
		}
		m = current
		return nil
	})
	if err != nil {
		return mission.Mission{}, store.Attempt{}, mission.Event{}, err
	}
	return m, attempt, terminated, nil
}
