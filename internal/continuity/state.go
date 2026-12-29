// Package continuity reserves a native turn before dispatch and atomically
// records confirmed state outside the worker's workspace. The directory must
// be trusted, controller-owned and inaccessible to the worker.
package continuity

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/sys/unix"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

var ErrState = errors.New("restart state unavailable, stale or awaiting reconciliation")

type Key struct{ Provider, Mission, Assignment, Model, Workspace string }
type Snapshot struct {
	Session, Artifact string
	Context, Rollout  []byte
	Used              int
}
type record struct {
	Version, Owner, Generation int
	Key                        Key
	Pending                    bool
	Previous                   Snapshot
}
type Lease struct {
	Previous Snapshot
	file     *os.File
	state    record
}

func (l *Lease) Close() {
	if l.file != nil {
		l.file.Close()
		l.file = nil
	}
}
func private(f *os.File, dir bool) bool {
	info, e := f.Stat()
	if e != nil {
		return false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid() && info.Mode().Perm()&0077 == 0 && ((dir && info.IsDir()) || (!dir && info.Mode().IsRegular() && st.Nlink == 1))
}
func Begin(dir string, k Key, generation int, artifact string) (*Lease, error) {
	if generation < 0 || artifact == "" || k.Mission == "" || k.Assignment == "" || k.Model == "" || !filepath.IsAbs(k.Workspace) || (k.Provider != "codex" && k.Provider != "claude-code") {
		return nil, ErrState
	}
	absolute, e := filepath.Abs(dir)
	if e != nil {
		return nil, ErrState
	}
	real, e := filepath.EvalSymlinks(absolute)
	if e != nil || real != absolute {
		return nil, ErrState
	}
	workspace, e := filepath.EvalSymlinks(k.Workspace)
	if e != nil || workspace != k.Workspace {
		return nil, ErrState
	}
	rel, e := filepath.Rel(workspace, real)
	if e != nil || filepath.IsLocal(rel) {
		return nil, ErrState
	}
	d, e := os.OpenFile(real, os.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
	if e != nil {
		return nil, ErrState
	}
	ok := false
	defer func() {
		if !ok {
			d.Close()
		}
	}()
	if !private(d, true) || unix.Flock(int(d.Fd()), unix.LOCK_EX|unix.LOCK_NB) != nil {
		return nil, ErrState
	}
	state := record{Version: 1, Owner: os.Getuid(), Key: k}
	f, e := os.OpenFile(filepath.Join(dir, "state"), os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if e == nil {
		defer f.Close()
		if !private(f, false) {
			return nil, ErrState
		}
		data, e := io.ReadAll(io.LimitReader(f, limit+1))
		check, b, found := bytes.Cut(data, []byte("\n"))
		var saved record
		if e != nil || len(data) > limit || !found || string(check) != fmt.Sprintf("%x", sha256.Sum256(b)) || json.Unmarshal(b, &saved) != nil || saved.Version != 1 || saved.Owner != state.Owner || saved.Key != k || saved.Pending || saved.Previous.Artifact != artifact || !valid(k, saved.Previous) {
			return nil, ErrState
		}
		state = saved
	} else if !os.IsNotExist(e) {
		return nil, ErrState
	}
	if state.Generation != generation {
		return nil, ErrState
	}
	state.Pending = true
	l := &Lease{state: state, file: d, Previous: state.Previous}
	if e = l.save(state); e != nil {
		return nil, e
	}
	ok = true
	return l, nil
}
func valid(k Key, s Snapshot) bool {
	return s.Session != "" && s.Artifact != "" && len(s.Context) > 0 && s.Used >= 0 && (k.Provider == "codex") == (len(s.Rollout) > 0)
}
func (l *Lease) Commit(s Snapshot) error {
	r := l.state
	if l.file == nil || !r.Pending || !valid(r.Key, s) || s.Used < r.Previous.Used || r.Generation > 0 && r.Previous.Session != s.Session {
		return ErrState
	}
	r.Pending = false
	r.Generation++
	r.Previous = s
	if e := l.save(r); e != nil {
		return e
	}
	l.state = r
	return nil
}

const limit = 4 << 20

func (l *Lease) save(r record) error {
	b, e := json.Marshal(r)
	if e != nil || len(b)+65 > limit {
		return ErrState
	}
	dir := l.file.Name()
	f, e := os.CreateTemp(dir, ".pending-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	_, e = fmt.Fprintf(f, "%x\n", sha256.Sum256(b))
	if e == nil {
		_, e = f.Write(b)
	}
	if e == nil {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e != nil {
		return e
	}
	if closeErr != nil {
		return closeErr
	}
	if e = os.Rename(f.Name(), filepath.Join(dir, "state")); e != nil {
		return e
	}
	return l.file.Sync()
}
