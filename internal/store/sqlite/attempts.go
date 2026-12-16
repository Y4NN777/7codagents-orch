package sqlite

import (
	"context"
	"database/sql"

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
