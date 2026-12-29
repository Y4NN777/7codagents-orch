package contextpack

import (
	"bytes"
	"encoding/json"
	"sort"
)

type savedNote struct{ Scope, Mission, ID, Mark string }
type savedContext struct {
	Version, SessionHash, Binding, Parent string
	Notes                                 []savedNote
}

// Encode stores only the confirmed parent, binding and source fingerprints.
// The session identifier travels separately in the private restart state.
func (c *Checkpoint) Encode() ([]byte, error) {
	if c == nil || c.session == "" || c.binding == "" || c.parent == "" {
		return nil, ErrSession
	}
	s := savedContext{Version: Version, SessionHash: hash(c.session), Binding: c.binding, Parent: c.parent}
	for k, v := range c.known {
		s.Notes = append(s.Notes, savedNote{k.scope, k.mission, k.id, v})
	}
	sort.Slice(s.Notes, func(i, j int) bool {
		a, b := s.Notes[i], s.Notes[j]
		if a.Scope != b.Scope {
			return a.Scope < b.Scope
		}
		if a.Mission != b.Mission {
			return a.Mission < b.Mission
		}
		return a.ID < b.ID
	})
	raw, e := json.Marshal(s)
	if e != nil {
		return nil, e
	}
	return append([]byte(hash(string(raw))+"\n"), raw...), nil
}
func Restore(data []byte, session string) (*Checkpoint, error) {
	digest, body, ok := bytes.Cut(data, []byte("\n"))
	var s savedContext
	if !ok || len(data) > 1<<20 || string(digest) != hash(string(body)) || json.Unmarshal(body, &s) != nil || s.Version != Version || session == "" || s.SessionHash != hash(session) || s.Binding == "" || s.Parent == "" {
		return nil, ErrSession
	}
	c := &Checkpoint{session: session, binding: s.Binding, parent: s.Parent, known: map[noteKey]string{}}
	for _, n := range s.Notes {
		k := noteKey{n.Scope, n.Mission, n.ID}
		if n.Mark == "" || c.known[k] != "" {
			return nil, ErrSession
		}
		c.known[k] = n.Mark
	}
	return c, nil
}
