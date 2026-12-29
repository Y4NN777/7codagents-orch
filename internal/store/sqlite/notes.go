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
	out := []store.SessionMatch{}
	err := s.visitSessions(ctx, scope, query, missionID, false, func(v store.SessionMatch, _ string) bool {
		out = append(out, v)
		return len(out) < 100
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Scan all matching attempts in one snapshot, independently of search pagination.
// Consecutive rows belong to the same run until the run ID changes.
func (s *DB) SummarizeSessions(ctx context.Context, scope, query, missionID string) (store.SessionSummary, error) {
	return s.summarize(ctx, scope, query, missionID, false)
}

// SummarizeNative excludes independent runs. The resume transaction checks
// every original source of every managed generation again before admission.
func (s *DB) SummarizeNative(ctx context.Context, scope, query, missionID string) (store.SessionSummary, error) {
	return s.summarize(ctx, scope, query, missionID, true)
}

func (s *DB) summarize(ctx context.Context, scope, query, missionID string, nativeOnly bool) (store.SessionSummary, error) {
	if !mission.ValidID(missionID) {
		return store.SessionSummary{}, store.ErrInvalidRun
	}
	summary := store.SessionSummary{Mission: missionID, Scope: scope, Outcomes: map[string]int{}, Excerpts: []store.SessionExcerpt{}}
	terms := strings.Fields(strings.ToLower(query))
	last := ""
	seen := map[string]bool{}
	err := s.visitSessions(ctx, scope, query, missionID, nativeOnly, func(v store.SessionMatch, body string) bool {
		summary.MatchedPairs++
		if last != v.Run {
			if last == "" {
				summary.LatestRun, summary.LatestOutcome = v.Run, v.Outcome
			}
			last = v.Run
			summary.Runs++
			summary.Outcomes[v.Outcome]++
		}
		if len(summary.Excerpts) < 8 {
			text, cut := focusedExcerpt(body, terms)
			if !seen[text] {
				seen[text] = true
				summary.Excerpts = append(summary.Excerpts, store.SessionExcerpt{SessionMatch: v, Text: text, Truncated: cut})
			}
		}
		return true
	})
	if err != nil {
		return store.SessionSummary{}, err
	}
	return summary, nil
}

func (s *DB) visitSessions(ctx context.Context, scope, query, missionID string, nativeOnly bool, visit func(store.SessionMatch, string) bool) error {
	terms := strings.Fields(strings.ToLower(query))
	if len(terms) == 0 || (scope != "project" && scope != "private" && scope != "shared") {
		return store.ErrInvalidRun
	}
	rows, err := s.db.QueryContext(ctx, `SELECT a.mission_id,a.run_id,a.outcome,a.ended_at,
 json_extract(src.value,'$.scope'),json_extract(src.value,'$.id'),json_extract(src.value,'$.revision'),
 json_extract(src.value,'$.digest'),json_extract(src.value,'$.mission_id'),(`+visibleNote+`)
 FROM attempts a LEFT JOIN native_turns n USING(mission_id,attempt)
 JOIN events e ON e.mission_id=a.mission_id AND e.attempt=a.attempt AND e.run_id=a.run_id
 JOIN json_each(e.payload_json,'$.context.sources') src ON src.type='object'
 WHERE e.type='run.started' AND e.source='controller' AND e.host_event_id='' AND a.ended_at<>''
 AND json_extract(e.payload_json,'$.context.scope')=? AND (?='' OR a.mission_id=?)
 AND (NOT ? OR n.generation IS NOT NULL)
 AND `+currentMemory+`
 ORDER BY a.ended_at DESC,a.run_id,src.key`, owner("private"), scope, missionID, missionID, nativeOnly, owner("private"))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var v store.SessionMatch
		var source, body string
		if err := rows.Scan(&v.Mission, &v.Run, &v.Outcome, &v.Ended, &v.Scope, &v.Note, &v.Revision, &v.Digest, &source, &body); err != nil {
			return err
		}
		if matchesNote(terms, v.Note, source, body) && !visit(v, body) {
			break
		}
	}
	return rows.Err()
}

// Prefer a window around the first matching term. A query may also match
// only metadata, in which case retain the beginning of the note.
func focusedExcerpt(body string, terms []string) (string, bool) {
	const limit = 256
	text := strings.Join(strings.Fields(body), " ")
	if len(text) <= limit {
		return text, false
	}
	lower := strings.ToLower(text)
	hit := len(lower)
	for _, term := range terms {
		if at := strings.Index(lower, term); at >= 0 && at < hit {
			hit = at
		}
	}
	start := 0
	if hit < len(lower) {
		// Unicode case mapping can change the number of bytes per rune.
		offset := utf8.RuneCountInString(lower[:hit])
		at := len(string([]rune(text)[:offset]))
		start = max(0, min(at-64, len(text)-limit))
		for !utf8.RuneStart(text[start]) {
			start++
		}
	}
	end := min(len(text), start+limit)
	for end < len(text) && !utf8.RuneStart(text[end]) {
		end--
	}
	return text[start:end], true
}
