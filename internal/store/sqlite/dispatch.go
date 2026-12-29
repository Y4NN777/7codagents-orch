package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

// Reserve never reclaims an earlier session, even after a crash.
func (s *DB) Reserve(ctx context.Context, id, contract string) error {
	if !mission.ValidID(id) || contract == "" {
		return store.ErrInvalidRun
	}
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		if err := changed(tx.ExecContext(ctx, `INSERT INTO dispatches(session,contract,state,updated) VALUES(?,?,'reserved',?) ON CONFLICT(session) DO UPDATE SET state='reserved',updated=excluded.updated
 WHERE state='scheduled' AND remote=0 AND dispatches.contract=excluded.contract AND due<=?`, id, contract, formatTime(time.Now()), time.Now().Unix())); err != nil {
			return err
		}
		return checkAllowance(ctx, tx, id)
	})
}

const pendingClaims = `(SELECT count(*) FROM dispatches x LEFT JOIN dispatch_charges c ON c.dispatch_id=x.session WHERE x.series=b.series AND x.state NOT IN ('scheduled','cancelled') AND c.dispatch_id IS NULL)`
const billed = `(SELECT coalesce(sum(c.amount),0) FROM dispatches x JOIN dispatch_charges c ON c.dispatch_id=x.session WHERE x.series=b.series)`

func checkAllowance(ctx context.Context, tx *sql.Tx, id string) error {
	// Include the new claim in the count. Roll the state transition back on
	// exhaustion. Division avoids overflow at the maximum integer ceiling.
	var exceeded bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(
 SELECT 1 FROM dispatch_budgets b JOIN dispatches d ON d.series=b.series
 WHERE d.session=? AND (`+billed+`>b.ceiling OR `+pendingClaims+`>(b.ceiling-`+billed+`)/b.reserve)
 )`, id).Scan(&exceeded)
	if err != nil {
		return err
	}
	if exceeded {
		return store.ErrBudget
	}
	return nil
}
func (s *DB) FinishDispatch(ctx context.Context, id, contract string, pass bool) error {
	state := "unverified"
	if pass {
		state = "verified"
	}
	return changed(s.db.ExecContext(ctx, `UPDATE dispatches SET state=?,updated=? WHERE session=? AND contract=? AND state='reserved'`, state, formatTime(time.Now()), id, contract))
}

const dispatchQuery = `SELECT session,contract,state,updated,due,remote,coalesce((SELECT expires FROM dispatch_leases l WHERE l.session=d.session),0),coalesce(d.series,''),coalesce(ceiling,0),coalesce(reserve,0),
 ` + pendingClaims + `,` + billed + `,coalesce(c.report_digest,''),coalesce(c.source_digest,''),coalesce(c.amount,0)
 FROM dispatches d LEFT JOIN dispatch_budgets b ON b.series=d.series LEFT JOIN dispatch_charges c ON c.dispatch_id=d.session`

func scanDispatch(row interface{ Scan(...any) error }) (store.Dispatch, error) {
	var d store.Dispatch
	var b store.DispatchBudget
	var n int64
	var charge store.Charge
	err := row.Scan(&d.Session, &d.Contract, &d.State, &d.Updated, &d.Due, &d.Remote, &d.LeaseUntil, &b.Series, &b.Ceiling, &b.Reserve, &n, &b.Charged, &charge.Report, &charge.Source, &charge.Amount)
	if d.State == "leased" && d.LeaseUntil <= time.Now().Unix() {
		d.State = "unknown"
	}
	if err == nil && b.Series != "" {
		b.Held = n * b.Reserve
		b.Remaining = b.Ceiling - b.Held - b.Charged
		if charge.Source != "" {
			charge.Session = d.Session
			charge.Contract = d.Contract
			d.Charge = &charge
		}
		d.Budget = &b
	}
	return d, err
}

func (s *DB) Dispatch(ctx context.Context, id string) (store.Dispatch, error) {
	d, err := scanDispatch(s.db.QueryRowContext(ctx, dispatchQuery+" WHERE session=?", id))
	if errors.Is(err, sql.ErrNoRows) {
		err = store.ErrNotFound
	}
	return d, err
}

func (s *DB) Schedule(ctx context.Context, id, contract string, due int64) error {
	if !mission.ValidID(id) || contract == "" || due < 1 {
		return store.ErrInvalidRun
	}
	return changed(s.db.ExecContext(ctx, `INSERT INTO dispatches(session,contract,state,updated,due) VALUES(?,?,'scheduled',?,?) ON CONFLICT DO NOTHING`, id, contract, formatTime(time.Now()), due))
}

// Only a pending timer can be definitively cancelled by a database write.
func (s *DB) CancelDispatch(ctx context.Context, id string) error {
	return changed(s.db.ExecContext(ctx, `UPDATE dispatches SET state=CASE state WHEN 'scheduled' THEN 'cancelled' ELSE 'stop_requested' END,updated=?
 WHERE session=? AND state IN ('scheduled','reserved','leased')`, formatTime(time.Now()), id))
}

// DispatchHistory shows the latest state per session, never the input data.
func (s *DB) DispatchHistory(ctx context.Context, limit int) ([]store.Dispatch, error) {
	if limit < 1 || limit > 100 {
		return nil, store.ErrInvalidRun
	}
	rows, err := s.db.QueryContext(ctx, dispatchQuery+` ORDER BY rtrim(updated,'Z') DESC,session LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []store.Dispatch{}
	for rows.Next() {
		d, err := scanDispatch(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// ScheduleSeries reserves all occurrence identities in one transaction.
// Each occurrence has its own due time, cancellation and single-use claim.
func (s *DB) ScheduleSeries(ctx context.Context, id, contract string, first, interval int64, count int) ([]store.Dispatch, error) {
	if count < 2 {
		return nil, store.ErrInvalidRun
	}
	return s.schedule(ctx, id, contract, first, interval, count, 0, 0, false)
}

func (s *DB) ScheduleBudget(ctx context.Context, id, contract string, first, interval int64, count int, ceiling, reserve int64) ([]store.Dispatch, error) {
	if ceiling <= 0 || reserve <= 0 || reserve > ceiling {
		return nil, store.ErrBudget
	}
	return s.schedule(ctx, id, contract, first, interval, count, ceiling, reserve, false)
}

func (s *DB) schedule(ctx context.Context, id, contract string, first, interval int64, count int, ceiling, reserve int64, remote bool) ([]store.Dispatch, error) {
	const lastSecond int64 = 253402300799
	if !mission.ValidID(id) || contract == "" || count < 1 || count > 1000 || first < 1 || first > lastSecond || count == 1 && interval != 0 || count > 1 && (interval < 1 || interval > (lastSecond-first)/int64(count-1)) {
		return nil, store.ErrInvalidRun
	}
	updated := formatTime(time.Now())
	var occurrences []store.Dispatch
	e := inTx(ctx, s.db, func(tx *sql.Tx) error {
		var series any
		if reserve > 0 {
			if e := changed(tx.ExecContext(ctx, `INSERT INTO dispatch_budgets VALUES(?,?,?) ON CONFLICT DO NOTHING`, id, ceiling, reserve)); e != nil {
				return e
			}
			series = id
		}
		for i := 0; i < count; i++ {
			name := id
			if count > 1 {
				name = fmt.Sprintf("%s.%d", id, i+1)
			}
			if !mission.ValidID(name) {
				return store.ErrInvalidRun
			}
			due := first + int64(i)*interval
			if e := changed(tx.ExecContext(ctx, `INSERT INTO dispatches(session,contract,state,updated,due,series,remote) VALUES(?,?,'scheduled',?,?,?,?) ON CONFLICT DO NOTHING`, name, contract, updated, due, series, remote)); e != nil {
				return e
			}
			d := store.Dispatch{Session: name, Contract: contract, State: "scheduled", Updated: updated, Due: due, Remote: remote}
			if reserve > 0 {
				d.Budget = &store.DispatchBudget{Series: id, Ceiling: ceiling, Reserve: reserve, Remaining: ceiling}
			}
			occurrences = append(occurrences, d)
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	return occurrences, nil
}

// PublishDispatch makes the bounded, digest-only report and final state
// visible together. Missing or cancelled claims cannot publish results.
func (s *DB) PublishDispatch(ctx context.Context, id, contract string, pass bool, data []byte) error {
	if len(data) == 0 || len(data) > 1<<20 {
		return store.ErrInvalidRun
	}
	state := "unverified"
	if pass {
		state = "verified"
	}
	return changed(s.db.ExecContext(ctx, `UPDATE dispatches SET state=?,updated=?,report=? WHERE session=? AND contract=? AND state='reserved' AND report IS NULL`, state, formatTime(time.Now()), string(data), id, contract))
}
func (s *DB) DispatchReport(ctx context.Context, id string) ([]byte, error) {
	var data []byte
	e := s.db.QueryRowContext(ctx, `SELECT report FROM dispatches WHERE session=? AND report IS NOT NULL AND state IN ('verified','unverified','reported')`, id).Scan(&data)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, store.ErrNotFound
	}
	return data, e
}

// DispatchTrace reads state and events from a single SQLite snapshot.
// A single-use dispatch has at most four transitions, including creation.
func (s *DB) DispatchTrace(ctx context.Context, id string) (store.DispatchTrace, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT d.contract,CASE WHEN d.state='leased' AND l.expires<=unixepoch() THEN 'unknown' ELSE d.state END,
 e.sequence,e.state,e.updated,e.baseline FROM dispatches d JOIN dispatch_events e USING(session)
 LEFT JOIN dispatch_leases l USING(session) WHERE d.session=? ORDER BY e.sequence`, id)
	if err != nil {
		return store.DispatchTrace{}, err
	}
	defer rows.Close()
	trace := store.DispatchTrace{Session: id}
	for rows.Next() {
		var ev store.DispatchEvent
		if err = rows.Scan(&trace.Contract, &trace.State, &ev.Sequence, &ev.State, &ev.Updated, &ev.Baseline); err != nil {
			return store.DispatchTrace{}, err
		}
		if ev.Sequence != len(trace.Events)+1 {
			return store.DispatchTrace{}, store.ErrStaleRevision
		}
		trace.Events = append(trace.Events, ev)
	}
	if err = rows.Err(); err != nil {
		return store.DispatchTrace{}, err
	}
	if len(trace.Events) == 0 {
		return store.DispatchTrace{}, store.ErrNotFound
	}
	return trace, nil
}
