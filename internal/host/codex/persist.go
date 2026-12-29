package codex

import (
	"encoding/json"
	"github.com/Y4NN777/7codagents-orch/internal/host"
	"path/filepath"
	"strings"
)

type savedRollout struct {
	Version                                           int
	Mission, Assignment, Workspace, Session, Relative string
	Data                                              []byte
}

// TakeRollout transfers a single sensitive transcript to a trusted private
// checkpoint. Never log it or export any other file from the disposable home.
func (h *Host) TakeRollout() ([]byte, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	r := h.pending
	if !h.rollingResume || r == nil {
		return nil, host.ErrInvalidSpec
	}
	data, e := json.Marshal(savedRollout{1, r.mission, r.assignment, r.workspace, r.session, r.relative, r.data})
	if e == nil {
		clear(r.data)
		h.pending = nil
	}
	return data, e
}
func (h *Host) LoadRollout(data []byte) error {
	var s savedRollout
	if !h.rollingResume || len(data) > 2<<20 || json.Unmarshal(data, &s) != nil || s.Version != 1 || !validSessionID(s.Session) || s.Mission == "" || s.Assignment == "" || !filepath.IsAbs(s.Workspace) || len(s.Data) == 0 || len(s.Data) > maxStateFileBytes {
		return host.ErrInvalidSpec
	}
	name := filepath.Base(s.Relative)
	if !filepath.IsLocal(s.Relative) || filepath.Clean(s.Relative) != s.Relative || !strings.HasPrefix(s.Relative, "sessions/") || !strings.HasPrefix(name, "rollout-") || !strings.HasSuffix(name, "-"+s.Session+".jsonl") {
		return host.ErrInvalidSpec
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.pending != nil {
		return host.ErrInvalidSpec
	}
	h.pending = &rollout{s.Mission, s.Assignment, s.Workspace, s.Session, s.Relative, s.Data}
	return nil
}
