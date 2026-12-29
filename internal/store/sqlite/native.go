package sqlite

import (
	"context"
	"database/sql"

	"github.com/Y4NN777/7codagents-orch/internal/store"
)

const turnQuery = `SELECT n.operation,n.generation,n.assignment,n.model,n.ceiling,n.reserved,n.charged,n.artifact,
 a.run_id,a.host,a.workspace,a.native_session_id,a.outcome,c.amount,c.source_digest,c.settled FROM native_turns n LEFT JOIN native_charges c USING(operation)
 JOIN attempts a USING(mission_id,attempt) WHERE n.mission_id=? ORDER BY n.generation`

func (s *DB) NativeTurns(ctx context.Context, id string) ([]store.NativeTurn, error) {
	return nativeTurns(ctx, s.db, id)
}
func nativeTurns(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, id string) ([]store.NativeTurn, error) {
	rows, e := q.QueryContext(ctx, turnQuery, id)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []store.NativeTurn
	for rows.Next() {
		var r store.NativeTurn
		var amount *int64
		var source, settled *string
		if e = rows.Scan(&r.Operation, &r.Generation, &r.Assignment, &r.Model, &r.Limit, &r.Reserve, &r.Cost, &r.Artifact, &r.RunID, &r.Host, &r.Workspace, &r.Session, &r.Outcome, &amount, &source, &settled); e != nil {
			return nil, e
		}
		if amount != nil {
			r.Bill = &store.NativeBill{Amount: *amount, Source: *source, Settled: *settled}
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func reserveNative(ctx context.Context, tx *sql.Tx, id string, attempt int, host string, w store.HostWorkspace) error {
	var count int
	var used int64
	if e := tx.QueryRowContext(ctx, `SELECT count(*),coalesce(sum(coalesce(c.amount,n.charged,n.reserved)),0) FROM native_turns n LEFT JOIN native_charges c USING(operation) WHERE mission_id=?`, id).Scan(&count, &used); e != nil {
		return e
	}
	r := w.Native
	if r == nil {
		if count > 0 && (host == "claude-code" || host == "codex") {
			return store.ErrBudget
		}
		return nil
	}
	if (host != "claude-code" && host != "codex") || r.Generation != count || r.Model == "" || r.Assignment == "" || r.Operation == "" || w.Digest == "" || count == 0 && r.Session != "" {
		return store.ErrInvalidRun
	}
	if r.Limit <= 0 || r.Reserve <= 0 || r.Reserve > r.Limit-used {
		return store.ErrBudget
	}
	if count > 0 {
		// Resuming a native conversation restores every prior turn. Recheck
		// previously disclosed notes even when the new prompt contains none.
		// This mission advances its own revision on every attempt. A different
		// source mission must still be at its recorded revision.
		// A raw turn has no new retrieval scope and cannot reset one.
		var nextScope any
		if w.Context != nil {
			nextScope = w.Context.Scope
		}
		var scopes int
		if err := tx.QueryRowContext(ctx, `SELECT count(DISTINCT scope) FROM (
 SELECT ? AS scope UNION ALL `+nativeScopes+` WHERE t.mission_id=? AND t.generation<?)`, nextScope, id, count).Scan(&scopes); err != nil {
			return err
		}
		if scopes > 1 {
			return store.ErrStaleRevision
		}
		var revoked bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(
 SELECT 1 FROM native_turns t JOIN events e USING(mission_id,attempt)
 JOIN json_each(e.payload_json,'$.context.sources') src ON json_type(e.payload_json,'$.context.sources')='array'
 WHERE t.mission_id=? AND e.type='run.started' AND e.source='controller' AND e.host_event_id=''
 AND NOT EXISTS(
`+visibleNote+`
 ))`, id, owner("private")).Scan(&revoked); err != nil {
			return err
		}
		if revoked {
			return store.ErrStaleRevision
		}
		var matches bool
		e := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM native_turns n JOIN attempts a USING(mission_id,attempt)
 WHERE mission_id=? AND generation=? AND attempt=? AND model=? AND assignment=? AND ceiling=? AND artifact=?
 AND a.host=? AND a.workspace=? AND a.native_session_id=? AND a.outcome='exited')`,
			id, count-1, attempt-1, r.Model, r.Assignment, r.Limit, w.Digest, host, w.Root, r.Session).Scan(&matches)
		if e != nil {
			return e
		}
		if !matches || r.Session == "" {
			return store.ErrInvalidRun
		}
	}
	_, e := tx.ExecContext(ctx, `INSERT INTO native_turns(mission_id,attempt,operation,generation,assignment,model,ceiling,reserved) VALUES(?,?,?,?,?,?,?,?)`, id, attempt, r.Operation, count, r.Assignment, r.Model, r.Limit, r.Reserve)
	return e
}

func settleNative(ctx context.Context, tx *sql.Tx, a store.Attempt, result store.RunResult) error {
	var managed bool
	if e := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM native_turns WHERE mission_id=? AND attempt=?)`, a.MissionID, a.Attempt).Scan(&managed); e != nil {
		return e
	}
	r := result.Native
	if r == nil {
		if managed && result.Outcome == store.RunExited {
			return store.ErrInvalidRun
		}
		return nil
	}
	if !managed || r.Cost != nil && *r.Cost < 0 {
		return store.ErrInvalidRun
	}
	if result.Outcome == store.RunExited {
		if r.Artifact == "" || a.NativeSessionID == "" {
			return store.ErrInvalidRun
		}
		var drift bool
		if e := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM native_turns n JOIN attempts a USING(mission_id,attempt)
 WHERE mission_id=? AND attempt<? AND native_session_id<>?)`, a.MissionID, a.Attempt, a.NativeSessionID).Scan(&drift); e != nil {
			return e
		}
		if drift {
			return store.ErrIdentityConflict
		}
	}
	_, e := tx.ExecContext(ctx, `UPDATE native_turns SET charged=?, artifact=? WHERE mission_id=? AND attempt=?`, r.Cost, r.Artifact, a.MissionID, a.Attempt)
	return e
}

// visibleNote checks one source in controller event e against the current
// note and the visibility used when the context was assembled.
const visibleNote = ` SELECT n.body FROM notes n JOIN missions m ON n.mission_id=m.mission_id
 WHERE n.body IS NOT NULL AND n.scope=json_extract(src.value,'$.scope')
 AND n.id=json_extract(src.value,'$.id') AND n.revision=json_extract(src.value,'$.revision')
 AND n.digest=json_extract(src.value,'$.digest') AND n.mission_id=json_extract(src.value,'$.mission_id')
 AND n.source_revision=json_extract(src.value,'$.source_revision')
 AND (n.mission_id=e.mission_id OR m.revision=n.source_revision)
 AND ((json_extract(e.payload_json,'$.context.scope')='shared' AND n.shared=1)
 OR (json_extract(e.payload_json,'$.context.scope')=n.scope AND n.owner=CASE WHEN n.scope='private' THEN ? ELSE -1 END))`

// Only the launch controller declares a retrieval scope. Missing scopes
// on raw prompts are NULL, so they do not replace inherited visibility.
const nativeScopes = `SELECT json_extract(launch.payload_json,'$.context.scope') AS scope
 FROM native_turns t JOIN events launch ON launch.mission_id=t.mission_id AND launch.attempt=t.attempt
 AND launch.type='run.started' AND launch.source='controller' AND launch.host_event_id=''`

// A managed attempt inherits all earlier turns, including notes that
// aren't repeated in its own manifest. Independent attempts stand alone.
const currentMemory = `(n.generation IS NULL OR (SELECT count(DISTINCT scope) FROM (
 ` + nativeScopes + ` WHERE t.mission_id=a.mission_id AND t.generation<=n.generation))<=1)
 AND NOT EXISTS(
 SELECT 1 FROM events e
 LEFT JOIN native_turns prior ON prior.mission_id=e.mission_id AND prior.attempt=e.attempt
 JOIN json_each(e.payload_json,'$.context.sources') src ON json_type(e.payload_json,'$.context.sources')='array'
 WHERE e.mission_id=a.mission_id AND (e.attempt=a.attempt OR prior.generation<n.generation)
 AND e.type='run.started' AND e.source='controller' AND e.host_event_id=''
 AND NOT EXISTS(` + visibleNote + `))`

// EconomicEvidence reads a consistent projection. A later failed check
// supersedes an earlier pass. Charged attempts without proof count as costs
// only. The provider cannot create controller verification receipts.
func (s *DB) EconomicEvidence(ctx context.Context, assignment, model, basis string, selection store.EconomicContext) ([]store.EconomicSample, error) {
	provider := store.CostProvider(basis)
	if provider == "" || (selection.Summary && !selection.Resume) || (selection.Scope != "project" && selection.Scope != "private" && selection.Scope != "shared") {
		return nil, store.ErrInvalidRun
	}
	billed := store.BilledBasis(basis)
	rows, e := s.db.QueryContext(ctx, `SELECT a.run_id,json_extract(start.payload_json,'$.context.format'),CASE WHEN ? THEN c.amount ELSE n.charged END,
 a.outcome='exited' AND n.artifact<>'' AND coalesce((
 SELECT json_extract(v.payload_json,'$.receipt.decision')='READY'
 AND json_extract(v.payload_json,'$.receipt.artifact.digest')=n.artifact
 AND json_extract(v.payload_json,'$.receipt.artifact.artifact_id')=a.run_id
 FROM events v WHERE v.mission_id=a.mission_id AND v.run_id=a.run_id AND v.attempt=a.attempt
 AND v.type='verification.completed' AND v.source='controller' AND v.host_event_id=''
 ORDER BY v.sequence DESC LIMIT 1),0)
 FROM native_turns n JOIN attempts a USING(mission_id,attempt)
 LEFT JOIN native_charges c ON c.operation=n.operation
 JOIN events start ON start.mission_id=a.mission_id AND start.run_id=a.run_id AND start.attempt=a.attempt
 AND start.type='run.started' AND start.source='controller' AND start.host_event_id=''
 WHERE n.assignment=? AND n.model=? AND (n.generation>0)=? AND a.ended_at<>''
 AND a.host=? AND CASE WHEN ? THEN c.amount IS NOT NULL ELSE n.charged>0 END
 AND json_extract(start.payload_json,'$.context.scope')=?
 AND (json_type(start.payload_json,'$.context.inputs."`+store.SessionSummaryInput+`"') IS NOT NULL)=?
 AND (json_type(start.payload_json,'$.context.inputs."`+store.SkillReportInput+`"') IS NOT NULL)=?
 AND json_extract(start.payload_json,'$.context.model')=n.model
 AND json_extract(start.payload_json,'$.context.format') IN ('markdown','json','toon')
 AND `+currentMemory+`
 ORDER BY a.ended_at DESC,a.run_id LIMIT 10000`, billed, assignment, model, selection.Resume, provider, billed, selection.Scope, selection.Summary, selection.Reports, owner("private"))
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []store.EconomicSample
	for rows.Next() {
		var v store.EconomicSample
		if e = rows.Scan(&v.RunID, &v.Format, &v.Cost, &v.Verified); e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// CurrentRunMemory reports which launches can still inform skill feedback.
// Missing controller records are absent from the map and therefore denied.
func (s *DB) CurrentRunMemory(ctx context.Context, mission string) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT a.run_id,`+currentMemory+`
 FROM attempts a LEFT JOIN native_turns n USING(mission_id,attempt)
 JOIN events launch ON launch.mission_id=a.mission_id AND launch.attempt=a.attempt AND launch.run_id=a.run_id
 WHERE a.mission_id=? AND launch.type='run.started' AND launch.source='controller' AND launch.host_event_id=''`, owner("private"), mission)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var run string
		var valid bool
		if err := rows.Scan(&run, &valid); err != nil {
			return nil, err
		}
		out[run] = valid
	}
	return out, rows.Err()
}
