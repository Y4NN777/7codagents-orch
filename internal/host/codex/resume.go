package codex

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Y4NN777/7codagents-orch/internal/host"
)

// Resumption uses an opt-in local rollout. Do not carry the
// writable home, configuration or account files over to the next process.
type rollout struct {
	mission, assignment, workspace, session, relative string
	data                                              []byte
}

func (r *run) rememberRollout() {
	id := r.session()
	if id == "" {
		return
	}
	var found *rollout
	err := filepath.WalkDir(filepath.Join(r.stateDir, "sessions"), func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), "rollout-") || !strings.HasSuffix(entry.Name(), "-"+id+".jsonl") {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if found != nil || !info.Mode().IsRegular() || info.Size() > maxStateFileBytes {
			return host.ErrInvalidSpec
		}
		rel, err := filepath.Rel(r.stateDir, path)
		if err != nil || !filepath.IsLocal(rel) {
			return host.ErrInvalidSpec
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, maxStateFileBytes+1))
		if err != nil || len(data) == 0 || len(data) > maxStateFileBytes {
			return host.ErrInvalidSpec
		}
		found = &rollout{r.missionID, r.assignmentID, r.work, id, rel, data}
		return nil
	})
	if err == nil && found != nil {
		r.h.mu.Lock()
		if r.h.pending != nil {
			clear(r.h.pending.data)
		}
		r.h.pending = found
		r.h.mu.Unlock()
	}
}

func (h *Host) restoreRollout(req runRequest, dir string) error {
	h.mu.Lock()
	saved := h.pending
	if saved == nil || saved.session != req.resumedSessionID || saved.mission != req.missionID || saved.assignment != req.assignmentID || saved.workspace != req.workspace {
		h.mu.Unlock()
		return fmt.Errorf("%w: no matching local rollout for resume", host.ErrInvalidSpec)
	}
	h.pending = nil
	h.mu.Unlock()
	defer clear(saved.data)
	path := filepath.Join(dir, saved.relative)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(saved.data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	return closeErr
}

// ForgetRollout drops the remaining transcript after a session ends.
func (h *Host) ForgetRollout() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.pending != nil {
		clear(h.pending.data)
		h.pending = nil
	}
}
