package sqlite

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

// Receive commits before acknowledging. Immutable rows make an identical
// retry safe even if the process died before replying to the first PUT.
func (s *DB) Receive(ctx context.Context, channel, session string, body []byte) (bool, error) {
	if !mission.ValidID(channel) || !mission.ValidID(session) || len(body) > 4096 || !json.Valid(body) {
		return false, store.ErrInvalidRun
	}
	res, e := s.db.ExecContext(ctx, `INSERT INTO delivery_inbox(channel,session,body,received) VALUES(?,?,?,?) ON CONFLICT(channel,session) DO NOTHING`, channel, session, string(body), formatTime(time.Now()))
	if e != nil {
		return false, e
	}
	n, e := res.RowsAffected()
	if e != nil || n == 1 {
		return n == 1, e
	}
	old, e := s.Inbox(ctx, channel, session)
	if e != nil {
		return false, e
	}
	if !bytes.Equal(old, body) {
		return false, store.ErrStaleRevision
	}
	return false, nil
}

func (s *DB) Inbox(ctx context.Context, channel, session string) ([]byte, error) {
	var b []byte
	e := s.db.QueryRowContext(ctx, `SELECT body FROM delivery_inbox WHERE channel=? AND session=?`, channel, session).Scan(&b)
	if errors.Is(e, sql.ErrNoRows) {
		e = store.ErrNotFound
	}
	return b, e
}
