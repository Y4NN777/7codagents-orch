package contextpack

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"slices"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

var ErrSession = errors.New("session or source continuity lost: start fresh")

type noteKey struct{ scope, mission, id string }

// Checkpoint contains fingerprints, never note bodies. Keep it in one
// controller for one native session and one authorized retrieval scope.
type Checkpoint struct {
	session, binding, parent string
	known                    map[noteKey]string
}
type Turn struct {
	Result
	Reused int
	next   Checkpoint
}

// Confirm only after verifying the host's successful terminal event,
// session identity and artifacts. A failed delivery must not advance state.
func (t Turn) Confirm(session string) (*Checkpoint, error) {
	c := t.next
	if session == "" || c.session != "" && session != c.session || c.parent == "" || c.parent != hash(t.Text) {
		return nil, ErrSession
	}
	c.session = session
	return &c, nil
}

// Continue consumes a fresh authorized snapshot. Repeat every mandatory
// source and changed record, even if the previous message would no longer fit.
func Continue(prev *Checkpoint, session string, m mission.Mission, notes []store.Note, o Options) (Turn, error) {
	if prev == nil || o.History == nil {
		return continueMode(prev, session, m, notes, o)
	}
	if o.History.validate() != nil {
		return Turn{}, ErrHistory
	}
	// Compare only modes covering the exact same source identities and versions.
	o.mode = "delta"
	best, e := continueMode(prev, session, m, notes, o)
	if e != nil {
		return Turn{}, e
	}
	for _, mode := range []string{"focused", "resend"} {
		opt := o
		opt.mode = mode
		if mode == "focused" {
			if len(o.History.Focus) == 0 {
				continue
			}
			opt.Require = append(slices.Clone(o.Require), o.History.Focus...)
		}
		candidate, err := continueMode(prev, session, m, notes, opt)
		if err != nil || candidate.Economy == nil || !maps.Equal(candidate.next.known, best.next.known) {
			continue
		}
		if best.Economy == nil || candidate.Economy.PerSuccess < best.Economy.PerSuccess {
			best = candidate
		}
	}
	return best, nil
}
func continueMode(prev *Checkpoint, session string, m mission.Mission, notes []store.Note, o Options) (Turn, error) {
	b, _ := json.Marshal([]any{Version, os.Getuid(), m.ID, o.Scope, o.Tokens.Model, o.Tokens.Encoding})
	c := Checkpoint{session: session, binding: hash(string(b)), known: map[noteKey]string{}}
	var t Turn
	if prev == nil {
		if session != "" {
			return t, ErrSession
		}
	} else {
		if session == "" || prev.session != session || prev.binding != c.binding {
			return t, ErrSession
		}
		o.Inputs = append(slices.Clone(o.Inputs), Input{"continuation", "Parent " + prev.parent + ". Reuse prior catalog data for omitted records. Current goal, constraints and updated records supersede previous versions."})
	}
	required := slices.Clone(o.Require)
	var send []store.Note
	marks := map[noteKey]string{}
	for _, n := range notes {
		if n.Stale || n.Mission == m.ID && n.SourceRevision != m.Revision {
			continue
		}
		key := noteKey{n.Scope, n.Mission, n.ID}
		if marks[key] != "" {
			return t, ErrSession
		}
		data, _ := json.Marshal(n)
		marks[key] = hash(string(data))
		if prev != nil && prev.known[key] != "" {
			if o.mode != "resend" && marks[key] == prev.known[key] && !slices.Contains(required, n.ID) {
				c.known[key] = marks[key]
				t.Reused++
				continue
			}
			required = append(required, n.ID)
		}
		send = append(send, n)
	}
	if prev != nil {
		for key := range prev.known {
			if marks[key] == "" {
				return Turn{}, ErrSession
			}
		}
	}
	o.Require = required
	r, e := Compile(m, send, o)
	if e != nil {
		return Turn{}, e
	}
	for _, s := range r.Sources {
		key := noteKey{s.Scope, s.Mission, s.ID}
		c.known[key] = marks[key]
	}
	c.parent = r.Digest
	t.Result, t.next = r, c
	return t, nil
}
