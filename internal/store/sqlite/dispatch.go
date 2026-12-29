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
	return changed(s.db.ExecContext(ctx, `INSERT INTO dispatches(session,contract,state,updated) VALUES(?,?,'reserved',?) ON CONFLICT DO NOTHING`, id, contract, formatTime(time.Now())))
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
	err := s.db.QueryRowContext(ctx, "SELECT session,contract,state,updated FROM dispatches WHERE session=?", id).Scan(&d.Session, &d.Contract, &d.State, &d.Updated)
	if errors.Is(err, sql.ErrNoRows) {
		err = store.ErrNotFound
	}
	return d, err
}
