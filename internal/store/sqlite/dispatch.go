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
	return changed(s.db.ExecContext(ctx, `INSERT INTO dispatches(session,contract,state,updated) VALUES(?,?,'reserved',?) ON CONFLICT(session) DO UPDATE SET state='reserved',updated=excluded.updated
 WHERE state='scheduled' AND dispatches.contract=excluded.contract AND due<=?`, id, contract, formatTime(time.Now()), time.Now().Unix()))
}
func (s *DB) FinishDispatch(ctx context.Context, id, contract string, pass bool) error {
	state := "unverified"
	if pass {
		state = "verified"
	}
	return changed(s.db.ExecContext(ctx, `UPDATE dispatches SET state=?,updated=? WHERE session=? AND contract=? AND state='reserved'`, state, formatTime(time.Now()), id, contract))
}
func (s *DB) Dispatch(ctx context.Context, id string) (store.Dispatch, error) {
	var d store.Dispatch
	err := s.db.QueryRowContext(ctx, "SELECT session,contract,state,updated,due FROM dispatches WHERE session=?", id).Scan(&d.Session, &d.Contract, &d.State, &d.Updated, &d.Due)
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
 WHERE session=? AND state IN ('scheduled','reserved')`, formatTime(time.Now()), id))
}

// DispatchHistory shows the latest state per session, never the input data.
func (s *DB) DispatchHistory(ctx context.Context, limit int) ([]store.Dispatch, error) {
	if limit < 1 || limit > 100 {
		return nil, store.ErrInvalidRun
	}
	rows, err := s.db.QueryContext(ctx, `SELECT session,contract,state,updated,due FROM dispatches ORDER BY rtrim(updated,'Z') DESC,session LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []store.Dispatch{}
	for rows.Next() {
		var d store.Dispatch
		if err := rows.Scan(&d.Session, &d.Contract, &d.State, &d.Updated, &d.Due); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// ScheduleSeries reserves all occurrence identities in one transaction.
// Each occurrence has its own due time, cancellation and single-use claim.
func (s *DB) ScheduleSeries(ctx context.Context, id, contract string, first, interval int64, count int) ([]store.Dispatch, error) {
	const lastSecond int64 = 253402300799
	if !mission.ValidID(id) || contract == "" || count < 2 || count > 1000 || interval < 1 || first < 1 || first > lastSecond || interval > (lastSecond-first)/int64(count-1) {
		return nil, store.ErrInvalidRun
	}
	updated := formatTime(time.Now())
	var occurrences []store.Dispatch
	e := inTx(ctx, s.db, func(tx *sql.Tx) error {
		for i := 0; i < count; i++ {
			name := fmt.Sprintf("%s.%d", id, i+1)
			if !mission.ValidID(name) {
				return store.ErrInvalidRun
			}
			due := first + int64(i)*interval
			if e := changed(tx.ExecContext(ctx, `INSERT INTO dispatches(session,contract,state,updated,due) VALUES(?,?,'scheduled',?,?) ON CONFLICT DO NOTHING`, name, contract, updated, due)); e != nil {
				return e
			}
			occurrences = append(occurrences, store.Dispatch{Session: name, Contract: contract, State: "scheduled", Updated: updated, Due: due})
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
	e := s.db.QueryRowContext(ctx, `SELECT report FROM dispatches WHERE session=? AND report IS NOT NULL AND state IN ('verified','unverified')`, id).Scan(&data)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, store.ErrNotFound
	}
	return data, e
}
