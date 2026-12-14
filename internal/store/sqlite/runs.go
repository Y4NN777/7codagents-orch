package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/execution"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

// BeginRun commits launch intent and Ready -> Running together. Unresolved
// attempts prevent redispatch even if a legacy manual transition sets Ready.
func (s *DB) BeginRun(ctx context.Context, expect int64, r execution.Record, now time.Time) error {
	if r.State != "Intent" || r.Revision != 1 || r.Process.PID != 0 || r.TerminationConfirmed {
		return store.ErrRunState
	}
	if err := validRun(r); err != nil {
		return err
	}
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		m, err := loadMissionTx(ctx, tx, r.MissionID)
		if err != nil {
			return err
		}
		if m.Revision != expect {
			return store.ErrStaleRevision
		}
		if m.State != mission.Ready {
			return store.ErrMissionState
		}
		var taskCount int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM tasks WHERE mission_id=?`, r.MissionID).Scan(&taskCount); err != nil {
			return err
		}
		if taskCount > 0 {
			return store.ErrTaskDispatchUnsupported
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO runs(run_id,mission_id,revision,state,record_json) VALUES(?,?,?,?,?)`, r.ID, r.MissionID, r.Revision, r.State, string(data))
		if err != nil {
			if isUnique(err) {
				return store.ErrRunExists
			}
			return err
		}
		if err := transitionRunMission(ctx, tx, m, mission.Running, "", now); err != nil {
			return err
		}
		return appendRunEvent(ctx, tx, r, "run.intent", now)
	})
}

func (s *DB) SaveRun(ctx context.Context, expect int64, r execution.Record, now time.Time) error {
	if err := validRun(r); err != nil {
		return err
	}
	if r.Revision != expect+1 {
		return store.ErrStaleRevision
	}
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		old, err := scanRun(tx.QueryRowContext(ctx, `SELECT record_json FROM runs WHERE mission_id=? AND run_id=?`, r.MissionID, r.ID))
		if err != nil {
			return err
		}
		if old.Revision != expect {
			return store.ErrStaleRevision
		}
		if old.State == "Finished" || r.State == "Intent" || (old.State == "Running" && r.State == "Running") || (old.State == "Uncertain" && r.State == "Running") {
			return store.ErrRunState
		}
		if old.State == "Intent" && r.State == "Finished" {
			if r.Process != (execution.Identity{}) || (r.Reason != "launch_failed" && r.Reason != "cancelled" && r.Reason != "timeout") {
				return store.ErrRunState
			}
		}
		if old.State == "Uncertain" && r.State == "Finished" && old.Process.PID == 0 {
			return store.ErrRunState
		}
		if old.MissionID != r.MissionID || old.AssignmentID != r.AssignmentID || old.Workspace != r.Workspace || old.StateDir != r.StateDir || !old.Deadline.Equal(r.Deadline) || !reflect.DeepEqual(old.Argv, r.Argv) {
			return store.ErrRunState
		}
		if old.Process.PID != 0 && old.Process != r.Process {
			return store.ErrRunState
		}
		data, err := json.Marshal(r)
		if err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, `UPDATE runs SET revision=?,state=?,record_json=? WHERE run_id=? AND revision=?`, r.Revision, r.State, string(data), r.ID, expect)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return store.ErrStaleRevision
		}
		typ := map[string]string{"Running": "run.started", "Finished": "run.finished", "Uncertain": "run.uncertain"}[r.State]
		if err := appendRunEvent(ctx, tx, r, typ, now); err != nil {
			return err
		}
		if r.State == "Running" {
			return nil
		}
		m, err := loadMissionTx(ctx, tx, r.MissionID)
		if err != nil {
			return err
		}
		if m.State != mission.Running {
			return nil
		}
		to := mission.Interrupted
		if r.State == "Finished" {
			switch r.Reason {
			case "exited":
				if r.ExitCode != nil && *r.ExitCode == 0 && !r.OutputTruncated {
					to = mission.Verifying
				} else {
					to = mission.Failed
				}
			case "exit_failed", "launch_failed":
				to = mission.Failed
			case "cancelled":
				to = mission.Cancelled
			}
		}
		return transitionRunMission(ctx, tx, m, to, r.Reason, now)
	})
}

func (s *DB) LoadRun(ctx context.Context, missionID, runID string) (execution.Record, error) {
	return scanRun(s.db.QueryRowContext(ctx, `SELECT record_json FROM runs WHERE mission_id=? AND run_id=?`, missionID, runID))
}

func scanRun(row rowScanner) (execution.Record, error) {
	var data string
	if err := row.Scan(&data); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return execution.Record{}, store.ErrNotFound
		}
		return execution.Record{}, err
	}
	var r execution.Record
	if err := json.Unmarshal([]byte(data), &r); err != nil {
		return r, err
	}
	if err := validRun(r); err != nil {
		return execution.Record{}, err
	}
	return r, nil
}

func validRun(r execution.Record) error {
	if r.SchemaVersion != "1" || r.Revision < 1 || !mission.ValidID(r.ID) || !mission.ValidID(r.MissionID) || !mission.ValidID(r.AssignmentID) || r.Workspace == "" || r.StateDir == "" || len(r.Argv) == 0 || r.Deadline.IsZero() {
		return store.ErrRunState
	}
	switch r.State {
	case "Intent", "Uncertain":
	case "Running":
		if r.Process.PID <= 1 || r.Process.Group != r.Process.PID || r.Process.StartTicks == "" || r.Process.BootID == "" {
			return store.ErrRunState
		}
	case "Finished":
		if !r.TerminationConfirmed || r.Reason == "" {
			return store.ErrRunState
		}
	default:
		return store.ErrRunState
	}
	return nil
}

func loadMissionTx(ctx context.Context, tx *sql.Tx, id string) (mission.Mission, error) {
	return scanMission(id, tx.QueryRowContext(ctx, `SELECT revision,state,reason,goal_json,created_at,updated_at FROM missions WHERE mission_id=?`, id))
}

func transitionRunMission(ctx context.Context, tx *sql.Tx, m mission.Mission, to mission.State, reason string, now time.Time) error {
	if !mission.CanTransition(m.State, to) {
		return store.ErrInvalidTransition
	}
	if mission.RequiresReason(to) && reason == "" {
		return store.ErrReasonRequired
	}
	result, err := tx.ExecContext(ctx, `UPDATE missions SET state=?,reason=?,revision=?,updated_at=? WHERE mission_id=? AND revision=?`, to, reason, m.Revision+1, formatTime(now), m.ID, m.Revision)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return store.ErrStaleRevision
	}
	seq, err := nextSequence(ctx, tx, m.ID)
	if err != nil {
		return err
	}
	return insertEvent(ctx, tx, makeEvent(m.ID, seq, "mission.transitioned", "", now, map[string]any{"from": string(m.State), "to": string(to), "revision": m.Revision + 1, "reason": reason}))
}

func appendRunEvent(ctx context.Context, tx *sql.Tx, r execution.Record, typ string, now time.Time) error {
	seq, err := nextSequence(ctx, tx, r.MissionID)
	if err != nil {
		return err
	}
	if typ == "" {
		return fmt.Errorf("%w: unknown event state", store.ErrRunState)
	}
	return insertEvent(ctx, tx, makeEvent(r.MissionID, seq, typ, "", now, map[string]any{"run": r}))
}
