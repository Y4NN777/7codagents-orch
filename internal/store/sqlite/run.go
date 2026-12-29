package sqlite

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Y4NN777/7codagents-orch/internal/coordination"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/policy"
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
	return s.beginRun(ctx, missionID, expectRevision, store.HostWorkspace{Root: workspace}, argv, "", now)
}

func (s *DB) BeginLocalRun(ctx context.Context, id string, revision int64, input store.HostWorkspace, argv []string, now time.Time) (mission.Mission, store.Attempt, mission.Event, error) {
	return s.beginRun(ctx, id, revision, input, argv, "", now)
}

// BeginHostRun is BeginRun for an attempt executed through a host adapter. It
// records the adapter host name on the attempt and in run.started. argv may be
// empty for native hosts whose prompt is delivered out of band.
func (s *DB) BeginHostRun(ctx context.Context, missionID string, expectRevision int64, input store.HostWorkspace, argv []string, hostName string, now time.Time) (mission.Mission, store.Attempt, mission.Event, error) {
	hostName = strings.TrimSpace(hostName)
	if hostName == "" {
		return mission.Mission{}, store.Attempt{}, mission.Event{}, fmt.Errorf("%w: empty host", store.ErrInvalidRun)
	}
	if len(hostName) > 64 {
		return mission.Mission{}, store.Attempt{}, mission.Event{}, fmt.Errorf("%w: host name too long", store.ErrInvalidRun)
	}
	return s.beginRun(ctx, missionID, expectRevision, input, argv, hostName, now)
}

func (s *DB) beginRun(ctx context.Context, missionID string, expectRevision int64, input store.HostWorkspace, argv []string, hostName string, now time.Time) (mission.Mission, store.Attempt, mission.Event, error) {
	workspace := strings.TrimSpace(input.Root)
	if workspace == "" {
		return mission.Mission{}, store.Attempt{}, mission.Event{}, fmt.Errorf("%w: empty workspace", store.ErrInvalidRun)
	}
	if hostName == "" && (len(argv) == 0 || strings.TrimSpace(argv[0]) == "") {
		return mission.Mission{}, store.Attempt{}, mission.Event{}, fmt.Errorf("%w: empty argv", store.ErrInvalidRun)
	}
	argvCopy := append([]string(nil), argv...)
	if argvCopy == nil {
		argvCopy = []string{}
	}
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
		if manifest := input.Context; manifest != nil {
			if manifest.Revision != current.Revision {
				return store.ErrStaleRevision
			}
			for _, n := range manifest.Sources {
				var ok bool
				err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM notes n JOIN missions m ON n.mission_id=m.mission_id
 WHERE n.scope=? AND n.id=? AND n.revision=? AND n.digest=? AND n.mission_id=? AND n.source_revision=? AND m.revision=n.source_revision
 AND ((?='shared' AND shared=1) OR (?=n.scope AND owner=?)))`, n.Scope, n.ID, n.Revision, n.Digest, n.Mission, n.SourceRevision, manifest.Scope, manifest.Scope, owner(n.Scope)).Scan(&ok)
				if err != nil {
					return err
				}
				if !ok {
					return store.ErrStaleRevision
				}
			}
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
		p, err := policy.Load(current.Goal.Constraints)
		if err != nil {
			return err
		}
		// The fixed mixed fixture uses its sole argument as the session key.
		// The active attempt is the lease, including across controller restarts.
		// transitionTx has acquired SQLite's writer lock before this lookup.
		if hostName == "mixed" {
			if p == nil || len(argvCopy) != 1 || strings.TrimSpace(argvCopy[0]) != argvCopy[0] || argvCopy[0] == "" || len(argvCopy[0]) > 128 {
				return policy.ErrDenied
			}
			var held bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM attempts WHERE host='mixed' AND ended_at='' AND json_extract(argv_json,'$[0]')=?)`, argvCopy[0]).Scan(&held); err != nil {
				return err
			}
			if held {
				return fmt.Errorf("%w: mixed session already leased", policy.ErrDenied)
			}
		}
		if hostName == "batch" {
			if p == nil || input.Request == nil || !input.Request.Isolated || len(argvCopy) != 2 {
				return policy.ErrDenied
			}
			tasks, deps, err := loadTasks(ctx, tx, missionID)
			if err != nil {
				return err
			}
			if len(tasks) == 0 || argvCopy[0] != mission.GraphDigest(tasks, deps) {
				return store.ErrStaleRevision
			}
			q := *input.Request
			if q.Graph != argvCopy[0] || q.Parallel < 1 || q.Parallel > coordination.MaxParallel || strconv.Itoa(q.Parallel) != argvCopy[1] {
				return policy.ErrDenied
			}
			q.Actor, q.Action, q.Resource, q.Authorization = policy.Controller, policy.Delegate, "isolated-bash", ""
			if p.Decide(q).Effect != policy.Allow {
				return policy.ErrDenied
			}
		}
		var decision policy.Decision
		if p != nil {
			if input.Request == nil || input.Revision == "" {
				return policy.ErrDenied
			}
			r := *input.Request
			r.Actor, r.Action, r.Resource = policy.Operator, policy.Launch, hostName
			if hostName == "" {
				r.Resource = "local"
			}
			r.Mission, r.Revision, r.Workspace, r.Attempt, r.Input = missionID, expectRevision, workspace, next, input.Digest
			if r != *input.Request {
				return policy.ErrDenied
			}
			decision = p.Decide(r)
			if decision.Effect != policy.Allow {
				return policy.ErrDenied
			}
		}
		runID := fmt.Sprintf("%s-run-%d", missionID, next)
		if err := checkRedirect(ctx, tx, missionID, next, runID, input.Native); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO attempts(mission_id, attempt, run_id, workspace, argv_json, host, started_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?)`,
			missionID, next, runID, workspace, string(argvJSON), hostName, formatTime(at)); err != nil {
			return fmt.Errorf("insert attempt: %w", err)
		}
		if err := reserveNative(ctx, tx, missionID, next, hostName, input); err != nil {
			return err
		}
		seq, err := nextSequence(ctx, tx, missionID)
		if err != nil {
			return err
		}
		payload := map[string]any{
			"workspace": workspace,
			"argv":      argvCopy,
		}
		if p != nil {
			payload["policy_digest"] = decision.Digest
		}
		if hostName != "" {
			payload["host"] = hostName
		}
		if input.Revision != "" {
			payload["base_revision"] = input.Revision
			payload["base_digest"] = input.Digest
		}
		if input.Context != nil {
			payload["context"] = input.Context
		}
		if n := input.Native; n != nil {
			if n.GatePID != 0 || n.GateIdentity != "" {
				if n.GatePID <= 0 || strings.TrimSpace(n.GateIdentity) == "" {
					return store.ErrInvalidRun
				}
				payload["exec_gate_pid"] = n.GatePID
				payload["exec_gate_identity"] = n.GateIdentity
			}
			if n.RedirectID != 0 {
				payload["redirect_id"] = n.RedirectID
				payload["redirect_digest"] = n.PromptDigest
			}
			payload["native_operation"] = n.Operation
			payload["generation"] = n.Generation
			payload["reserved_nusd"] = n.Reserve
		}
		started = makeEvent(missionID, seq, "run.started", "", at, payload)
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
			Host:      hostName,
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

const attemptColumns = `mission_id, attempt, run_id, workspace, host, native_session_id, argv_json, pid, pid_start,
	outcome, exit_code, signal, reason, started_at, ended_at`

func scanAttempt(row rowScanner) (store.Attempt, error) {
	var (
		a                  store.Attempt
		argvJSON, outcome  string
		startedAt, endedAt string
	)
	if err := row.Scan(&a.MissionID, &a.Attempt, &a.RunID, &a.Workspace, &a.Host, &a.NativeSessionID, &argvJSON,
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

// RecordNativeSession stores the native session identity reported by a host
// for an active attempt. Re-recording the same value is idempotent; a
// different value is refused with ErrIdentityConflict. It appends no event.
func (s *DB) RecordNativeSession(ctx context.Context, missionID, runID, sessionID string) error {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" || len(sessionID) > 256 || strings.ContainsAny(sessionID, "\x00\r\n") {
		return fmt.Errorf("%w: invalid native session id", store.ErrInvalidRun)
	}
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		var (
			existing string
			endedAt  string
		)
		err := tx.QueryRowContext(ctx,
			`SELECT native_session_id, ended_at FROM attempts WHERE mission_id = ? AND run_id = ?`,
			missionID, runID).Scan(&existing, &endedAt)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: %q", store.ErrAttemptNotFound, runID)
		}
		if err != nil {
			return err
		}
		if existing == sessionID {
			return nil
		}
		if existing != "" {
			return fmt.Errorf("%w: attempt %q already has a different native session id", store.ErrIdentityConflict, runID)
		}
		if endedAt != "" {
			return fmt.Errorf("%w: %q", store.ErrAttemptNotActive, runID)
		}
		res, err := tx.ExecContext(ctx,
			`UPDATE attempts SET native_session_id = ?
			 WHERE mission_id = ? AND run_id = ? AND ended_at = '' AND native_session_id = ''`,
			sessionID, missionID, runID)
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
		return nil
	})
}

const (
	maxObservationHostIDBytes  = 256
	maxObservationPayloadBytes = 2 << 20
)

var observationTypePattern = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$`)

func validObservationType(typ string) bool {
	if !observationTypePattern.MatchString(typ) {
		return false
	}
	switch typ {
	case "run.started", "run.terminated", "run.reconciled":
		return false
	}
	return !strings.HasPrefix(typ, "mission.") && !strings.HasPrefix(typ, "verification.")
}

// AppendObservation appends one non-control host observation to the mission
// journal idempotently. Identity is (RunID, Attempt, HostEventID). Replaying
// the same observation returns the already-recorded event with appended=false;
// reusing the identity with a different type, source, sequence or payload
// returns ErrObservationConflict. The controller owns run.started,
// run.terminated and run.reconciled, so those types are refused.
func (s *DB) AppendObservation(ctx context.Context, missionID string, observation store.Observation) (mission.Event, bool, error) {
	if strings.TrimSpace(missionID) == "" || strings.TrimSpace(observation.RunID) == "" || observation.Attempt < 1 {
		return mission.Event{}, false, fmt.Errorf("%w: mission_id, run_id and attempt are required", store.ErrInvalidRun)
	}
	hostEventID := strings.TrimSpace(observation.HostEventID)
	if hostEventID == "" || len(hostEventID) > maxObservationHostIDBytes {
		return mission.Event{}, false, fmt.Errorf("%w: valid host_event_id is required", store.ErrInvalidRun)
	}
	if observation.HostSequence < 1 {
		return mission.Event{}, false, fmt.Errorf("%w: host sequence must be positive", store.ErrInvalidRun)
	}
	typ := strings.TrimSpace(observation.Type)
	if !validObservationType(typ) {
		return mission.Event{}, false, fmt.Errorf("%w: observation type %q is invalid or controller-owned", store.ErrInvalidRun, observation.Type)
	}
	source := strings.TrimSpace(observation.Source)
	if source == "" {
		return mission.Event{}, false, fmt.Errorf("%w: observation source is required", store.ErrInvalidRun)
	}
	if observation.Timestamp.IsZero() {
		return mission.Event{}, false, fmt.Errorf("%w: observation timestamp is required", store.ErrInvalidRun)
	}
	payload := observation.Payload
	if payload == nil {
		payload = map[string]any{}
	}
	payloadJSON, err := json.Marshal(payload)
	if err != nil {
		return mission.Event{}, false, fmt.Errorf("%w: observation payload: %v", store.ErrInvalidRun, err)
	}
	if len(payloadJSON) > maxObservationPayloadBytes {
		return mission.Event{}, false, fmt.Errorf("%w: observation payload %d bytes exceeds limit", store.ErrInvalidRun, len(payloadJSON))
	}

	var (
		event    mission.Event
		appended bool
	)
	err = inTx(ctx, s.db, func(tx *sql.Tx) error {
		var (
			existing     mission.Event
			taskID       sql.NullString
			existingSeq  int64
			timestamp    string
			existingJSON string
		)
		err := tx.QueryRowContext(ctx,
			`SELECT event_id, mission_id, task_id, run_id, attempt, sequence, type, source, timestamp, payload_json, host_sequence
			 FROM events WHERE run_id = ? AND attempt = ? AND host_event_id = ?`,
			observation.RunID, observation.Attempt, hostEventID).Scan(
			&existing.EventID, &existing.MissionID, &taskID, &existing.RunID, &existing.Attempt,
			&existing.Sequence, &existing.Type, &existing.Source, &timestamp, &existingJSON, &existingSeq)
		if err == nil {
			if existing.MissionID != missionID || existing.Type != typ || existing.Source != source ||
				existingSeq != observation.HostSequence {
				return fmt.Errorf("%w: host event %q", store.ErrObservationConflict, hostEventID)
			}
			if err := json.Unmarshal([]byte(existingJSON), &existing.Payload); err != nil {
				return fmt.Errorf("event %s payload: %w", existing.EventID, err)
			}
			var incoming map[string]any
			if err := json.Unmarshal(payloadJSON, &incoming); err != nil {
				return err
			}
			same, err := sameJSON(existing.Payload, incoming)
			if err != nil {
				return err
			}
			if !same {
				return fmt.Errorf("%w: host event %q payload differs", store.ErrObservationConflict, hostEventID)
			}
			at, err := parseTime(timestamp)
			if err != nil {
				return err
			}
			existing.SchemaVersion = "1"
			existing.TaskID = taskID.String
			existing.Timestamp = at
			event = existing
			appended = false
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}

		var (
			attempt int
			endedAt string
		)
		err = tx.QueryRowContext(ctx,
			`SELECT attempt, ended_at FROM attempts WHERE mission_id = ? AND run_id = ? AND attempt = ?`,
			missionID, observation.RunID, observation.Attempt).Scan(&attempt, &endedAt)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: %q attempt %d", store.ErrAttemptNotFound, observation.RunID, observation.Attempt)
		}
		if err != nil {
			return err
		}
		if endedAt != "" {
			return fmt.Errorf("%w: %q", store.ErrAttemptNotActive, observation.RunID)
		}
		seq, err := nextSequence(ctx, tx, missionID)
		if err != nil {
			return err
		}
		at := observation.Timestamp.UTC()
		event = mission.Event{
			SchemaVersion: "1",
			EventID:       fmt.Sprintf("%s-%06d", missionID, seq),
			MissionID:     missionID,
			RunID:         observation.RunID,
			Attempt:       observation.Attempt,
			Sequence:      seq,
			Timestamp:     at,
			Source:        source,
			Type:          typ,
			Payload:       payload,
		}
		if err := insertEventWithHost(ctx, tx, event, hostEventID, observation.HostSequence); err != nil {
			if isUnique(err) {
				return fmt.Errorf("%w: host event %q", store.ErrObservationConflict, hostEventID)
			}
			return err
		}
		appended = true
		return nil
	})
	if err != nil {
		return mission.Event{}, false, err
	}
	return event, appended, nil
}

func sameJSON(a, b any) (bool, error) {
	left, err := json.Marshal(a)
	if err != nil {
		return false, err
	}
	right, err := json.Marshal(b)
	if err != nil {
		return false, err
	}
	return bytes.Equal(left, right), nil
}

// FinishRun records the observed end of the active attempt, moves the mission
// to the state its outcome implies and appends the events in one transaction.
// A run that is not active, or a mission that cannot move to that state, is
// refused without writing anything. RunLost is not accepted here: only
// reconciliation can declare a worker lost.
func (s *DB) FinishRun(ctx context.Context, missionID, runID string, result store.RunResult, now time.Time) (mission.Mission, store.Attempt, mission.Event, error) {
	if err := result.Validate(); err != nil {
		return mission.Mission{}, store.Attempt{}, mission.Event{}, err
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
		if err := settleNative(ctx, tx, attempt, result); err != nil {
			return err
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
		payload := map[string]any{
			"outcome":   string(result.Outcome),
			"exit_code": result.ExitCode,
			"signal":    result.Signal,
			"reason":    reason,
		}
		if attempt.Host != "" {
			payload["host"] = attempt.Host
		}
		for key, value := range result.Extra {
			switch key {
			case "outcome", "exit_code", "signal", "reason", "host":
				continue
			}
			payload[key] = value
		}
		extraJSON, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("%w: terminated payload: %v", store.ErrInvalidRun, err)
		}
		if len(extraJSON) > maxObservationPayloadBytes {
			return fmt.Errorf("%w: terminated payload %d bytes exceeds limit", store.ErrInvalidRun, len(extraJSON))
		}
		terminated = makeEvent(missionID, seq, "run.terminated", "", at, payload)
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
