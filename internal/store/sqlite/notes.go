package sqlite

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

func owner(scope string) int {
	if scope == "private" {
		return os.Getuid()
	}
	return -1
}
func writable(scope, id string) bool {
	return (scope == "private" || scope == "project") && mission.ValidID(id)
}

func (s *DB) PutNote(ctx context.Context, input store.Note, expect int64) (store.Note, error) {
	if !writable(input.Scope, input.ID) || !mission.ValidID(input.Mission) || !utf8.ValidString(input.Body) || strings.TrimSpace(input.Body) == "" || len(input.Body) > 8192 || expect < 0 {
		return store.Note{}, store.ErrInvalidRun
	}
	n := store.Note{Scope: input.Scope, ID: input.ID, Body: input.Body, Mission: input.Mission, Revision: expect + 1, Updated: formatTime(time.Now())}
	uid := owner(n.Scope)
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, "SELECT revision FROM missions WHERE mission_id=?", n.Mission).Scan(&n.SourceRevision)
		if errors.Is(err, sql.ErrNoRows) {
			return store.ErrNotFound
		}
		if err != nil {
			return err
		}
		b, err := json.Marshal(n)
		if err != nil {
			return err
		}
		n.Digest = fmt.Sprintf("sha256:%x", sha256.Sum256(b))
		var result sql.Result
		if expect == 0 {
			result, err = tx.ExecContext(ctx, `INSERT INTO notes(scope,owner,id,revision,mission_id,source_revision,body,digest,updated)
 VALUES(?,?,?,1,?,?,?,?,?) ON CONFLICT DO NOTHING`, n.Scope, uid, n.ID, n.Mission, n.SourceRevision, n.Body, n.Digest, n.Updated)
		} else {
			result, err = tx.ExecContext(ctx, `UPDATE notes SET revision=revision+1,mission_id=?,source_revision=?,body=?,digest=?,updated=?,shared=0
 WHERE scope=? AND owner=? AND id=? AND revision=? AND body IS NOT NULL`, n.Mission, n.SourceRevision, n.Body, n.Digest, n.Updated, n.Scope, uid, n.ID, expect)
		}
		return changed(result, err)
	})
	return n, err
}
func changed(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return store.ErrStaleRevision
	}
	return nil
}
func (s *DB) ChangeNote(ctx context.Context, scope, id string, expect int64, action, approval string) error {
	if !writable(scope, id) || expect < 1 {
		return store.ErrInvalidRun
	}
	args := []any{scope, owner(scope), id, expect}
	const where = " WHERE scope=? AND owner=? AND id=? AND revision=? AND body IS NOT NULL"
	switch action {
	case "share":
		if approval == "" {
			return store.ErrInvalidRun
		}
		return changed(s.db.ExecContext(ctx, "UPDATE notes SET shared=1"+where+" AND digest=? AND source_revision=(SELECT revision FROM missions WHERE mission_id=notes.mission_id)", append(args, approval)...))
	case "delete":
		return changed(s.db.ExecContext(ctx, "UPDATE notes SET shared=0,body=NULL,mission_id=NULL,source_revision=NULL,digest=NULL,revision=revision+1"+where, args...))
	}
	return store.ErrInvalidRun
}
func (s *DB) SearchNotes(ctx context.Context, scope, query string) ([]store.Note, error) {
	if scope != "private" && scope != "project" && scope != "shared" {
		return nil, store.ErrInvalidRun
	}
	rows, err := s.db.QueryContext(ctx, `SELECT n.scope,id,n.revision,n.mission_id,source_revision,body,digest,updated,source_revision<>m.revision FROM notes n JOIN missions m ON m.mission_id=n.mission_id
 WHERE ((n.scope=? AND owner=?) OR (?='shared' AND shared=1))
 ORDER BY updated DESC,scope,id,digest`, scope, owner(scope), scope)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []store.Note{}
	terms := strings.Fields(strings.ToLower(query))
	for rows.Next() {
		var n store.Note
		if err := rows.Scan(&n.Scope, &n.ID, &n.Revision, &n.Mission, &n.SourceRevision, &n.Body, &n.Digest, &n.Updated, &n.Stale); err != nil {
			return nil, err
		}
		if matchesNote(terms, n.ID, n.Mission, n.Body) {
			out = append(out, n)
			if len(out) == 100 {
				break
			}
		}
	}
	return out, rows.Err()
}

func matchesNote(terms []string, id, mission, body string) bool {
	text := strings.ToLower(id + " " + mission + " " + body)
	for _, term := range terms {
		if !strings.Contains(text, term) {
			return false
		}
	}
	return true
}

// SearchSessions checks the original retrieval scope as well as current
// visibility. Sharing a note later cannot publish private launch history.
func (s *DB) SearchSessions(ctx context.Context, scope, query, missionID string) ([]store.SessionMatch, error) {
	terms := strings.Fields(strings.ToLower(query))
	if len(terms) == 0 || (scope != "project" && scope != "private" && scope != "shared") {
		return nil, store.ErrInvalidRun
	}
	rows, err := s.db.QueryContext(ctx, `SELECT a.mission_id,a.run_id,a.outcome,a.ended_at,
 json_extract(src.value,'$.scope'),json_extract(src.value,'$.id'),json_extract(src.value,'$.revision'),
 json_extract(src.value,'$.digest'),json_extract(src.value,'$.mission_id'),(`+visibleNote+`)
 FROM attempts a LEFT JOIN native_turns n USING(mission_id,attempt)
 JOIN events e ON e.mission_id=a.mission_id AND e.attempt=a.attempt AND e.run_id=a.run_id
 JOIN json_each(e.payload_json,'$.context.sources') src ON src.type='object'
 WHERE e.type='run.started' AND e.source='controller' AND e.host_event_id='' AND a.ended_at<>''
 AND json_extract(e.payload_json,'$.context.scope')=? AND (?='' OR a.mission_id=?)
 AND `+currentMemory+`
 ORDER BY a.ended_at DESC,a.run_id,src.key`, owner("private"), scope, missionID, missionID, owner("private"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []store.SessionMatch{}
	for rows.Next() {
		var v store.SessionMatch
		var source, body string
		if err := rows.Scan(&v.Mission, &v.Run, &v.Outcome, &v.Ended, &v.Scope, &v.Note, &v.Revision, &v.Digest, &source, &body); err != nil {
			return nil, err
		}
		if matchesNote(terms, v.Note, source, body) {
			out = append(out, v)
			if len(out) == 100 {
				break
			}
		}
	}
	return out, rows.Err()
}
