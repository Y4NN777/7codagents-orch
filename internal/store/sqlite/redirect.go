package sqlite

import (
	"context"
	"database/sql"
	"regexp"
	"strings"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/store"
)

var rawPromptDigest = regexp.MustCompile("^sha256:[0-9a-f]{64}$")

func (s *DB) QueueRedirect(ctx context.Context, missionID, runID, digest string) (store.Redirect, error) {
	return insertRedirect(ctx, s.db, missionID, runID, digest, "", -1)
}

func insertRedirect(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, missionID, runID, digest, operation string, after int64) (store.Redirect, error) {
	if !rawPromptDigest.MatchString(strings.TrimPrefix(digest, "context:")) {
		return store.Redirect{}, store.ErrInvalidRun
	}
	r := store.Redirect{Mission: missionID, Run: runID, Digest: digest, State: "pending", Created: formatTime(time.Now())}
	err := q.QueryRowContext(ctx, `INSERT INTO native_redirects(mission_id,attempt,digest,state,created)
 SELECT a.mission_id,a.attempt,?,'pending',? FROM attempts a JOIN native_turns n USING(mission_id,attempt)
 JOIN missions m USING(mission_id)
 WHERE a.mission_id=? AND a.run_id=? AND a.attempt=(SELECT max(attempt) FROM attempts WHERE mission_id=a.mission_id)
 AND ((m.state='Running' AND a.ended_at='') OR (m.state='Verifying' AND a.outcome='exited' AND a.native_session_id<>'' AND n.artifact<>''))
 AND (?=-1 OR (n.operation=? AND ?=coalesce((SELECT max(id) FROM native_redirects WHERE mission_id=a.mission_id),0)))
 ON CONFLICT DO NOTHING RETURNING id`, digest, r.Created, missionID, runID, after, operation, after).Scan(&r.ID)
	if err == sql.ErrNoRows {
		return store.Redirect{}, store.ErrRedirect
	}
	return r, err
}

func (s *DB) WithdrawRedirect(ctx context.Context, missionID string, id int64) error {
	return changed(s.db.ExecContext(ctx, `UPDATE native_redirects SET state='withdrawn',resolved=? WHERE mission_id=? AND id=? AND state='pending'`, formatTime(time.Now()), missionID, id))
}

func (s *DB) Redirects(ctx context.Context, missionID string) ([]store.Redirect, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT r.id,r.mission_id,a.run_id,r.digest,r.state,r.created,r.resolved,r.admitted_run
 FROM native_redirects r JOIN attempts a USING(mission_id,attempt) WHERE r.mission_id=? ORDER BY r.id`, missionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []store.Redirect{}
	for rows.Next() {
		var r store.Redirect
		if err := rows.Scan(&r.ID, &r.Mission, &r.Run, &r.Digest, &r.State, &r.Created, &r.Resolved, &r.AdmittedRun); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// A pending request prevents unrelated launches and approval. Resolve only
// inside the transaction that reserves the successor and records its start.
func checkRedirect(ctx context.Context, tx *sql.Tx, missionID string, next int, runID string, w store.HostWorkspace) error {
	n := w.Native
	var id int64
	var attempt int
	var digest string
	err := tx.QueryRowContext(ctx, "SELECT id,attempt,digest FROM native_redirects WHERE mission_id=? AND state='pending'", missionID).Scan(&id, &attempt, &digest)
	if err == sql.ErrNoRows {
		if n != nil && n.RedirectID != 0 {
			return store.ErrRedirect
		}
		return nil
	}
	if err != nil {
		return err
	}
	if n == nil || attempt+1 != next || n.RedirectID != id || !rawPromptDigest.MatchString(n.PromptDigest) {
		return store.ErrRedirect
	}
	// A copied rendering cannot substitute for a fresh compiled manifest.
	expected := n.PromptDigest
	if w.Context != nil {
		if w.Context.Digest != n.PromptDigest {
			return store.ErrRedirect
		}
		expected = "context:" + expected
	}
	if expected != digest {
		return store.ErrRedirect
	}
	return changed(tx.ExecContext(ctx, "UPDATE native_redirects SET state='admitted',resolved=?,admitted_run=? WHERE id=? AND state='pending'", formatTime(time.Now()), runID, id))
}

// ApplyRedirect returns the original decision even after withdrawal or
// admission. Never search past an intervening decision for a digest match.
func (s *DB) ApplyRedirect(ctx context.Context, p store.RedirectPlan) (store.Redirect, error) {
	var r store.Redirect
	var rOperation string
	if p.After < 0 || p.Operation == "" {
		return r, store.ErrRedirect
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return r, err
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, `SELECT r.id,r.mission_id,a.run_id,r.digest,r.state,r.created,r.resolved,r.admitted_run,n.operation
 FROM native_redirects r JOIN attempts a USING(mission_id,attempt) JOIN native_turns n USING(mission_id,attempt)
 WHERE r.mission_id=? AND r.id>? ORDER BY r.id LIMIT 1`, p.Mission, p.After).Scan(&r.ID, &r.Mission, &r.Run, &r.Digest, &r.State, &r.Created, &r.Resolved, &r.AdmittedRun, &rOperation)
	if err == nil {
		if r.Run != p.Run || r.Digest != p.Digest || rOperation != p.Operation {
			return store.Redirect{}, store.ErrRedirect
		}
		if p.After != 0 {
			var found int
			if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM native_redirects WHERE mission_id=? AND id=?", p.Mission, p.After).Scan(&found); err != nil {
				return store.Redirect{}, err
			}
			if found != 1 {
				return store.Redirect{}, store.ErrRedirect
			}
		}
		return r, nil
	}
	if err != sql.ErrNoRows {
		return store.Redirect{}, err
	}
	r, err = insertRedirect(ctx, tx, p.Mission, p.Run, p.Digest, p.Operation, p.After)
	if err != nil {
		return store.Redirect{}, err
	}
	return r, tx.Commit()
}
