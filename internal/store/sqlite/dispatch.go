package sqlite

import (
	"context"
	"database/sql"
	"errors"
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
