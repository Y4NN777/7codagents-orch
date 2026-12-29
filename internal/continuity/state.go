// Package continuity reserves a native turn before dispatch and atomically
// records confirmed state outside the worker's workspace. The directory must
// be trusted, controller-owned and inaccessible to the worker.
package continuity

import (
	"crypto/cipher"

	"encoding/json"
	"errors"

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
	Staged                     bool
	Version, Owner, Generation int
	Key                        Key
	Pending                    bool
	Previous                   Snapshot
}
type Lease struct {
	Recovered bool
	Previous  Snapshot
	file      *os.File
	state     record
	box       cipher.AEAD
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
	box, e := envelope(real, workspace)
	if e != nil {
		return nil, ErrState
	}
	state := record{Version: 2, Owner: os.Getuid(), Key: k}
	f, e := os.OpenFile(filepath.Join(dir, "state"), os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if e == nil {
		defer f.Close()
		if !private(f, false) {
			return nil, ErrState
		}
		data, e := io.ReadAll(io.LimitReader(f, limit+1))
		if e != nil || len(data) > limit || len(data) < box.NonceSize() {
			return nil, ErrState
		}
		b, e := box.Open(nil, data[:box.NonceSize()], data[box.NonceSize():], []byte(real))
		defer clear(b)
		var saved record
		if e != nil || json.Unmarshal(b, &saved) != nil || saved.Version != 2 || saved.Owner != state.Owner || saved.Key != k || saved.Pending || saved.Previous.Artifact != artifact || !valid(k, saved.Previous) {
			return nil, ErrState
		}
		state = saved
	} else if !os.IsNotExist(e) {
		return nil, ErrState
	}
	if state.Generation != generation {
		return nil, ErrState
	}
	recovered := state.Staged
	state.Staged = false
	state.Pending = true
	l := &Lease{Recovered: recovered, box: box, state: state, file: d, Previous: state.Previous}
	if e = l.save(state); e != nil {
		return nil, e
	}
	ok = true
	return l, nil
}
func valid(k Key, s Snapshot) bool {
	return s.Session != "" && s.Artifact != "" && len(s.Context) > 0 && s.Used >= 0 && (k.Provider == "codex") == (len(s.Rollout) > 0)
}

// Stage persists a successful terminal result after independent artifact
// verification. A new controller must supply the same digest and next
// generation to consume it. An unknown outcome never reaches this point.
func (l *Lease) Stage(s Snapshot) error {
	r := l.state
	if l.file == nil || !r.Pending || !valid(r.Key, s) || s.Used < r.Previous.Used || r.Generation > 0 && r.Previous.Session != s.Session {
		return ErrState
	}
	r.Pending = false
	r.Staged = true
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
	defer clear(b)
	dir := l.file.Name()
	ciphertext, e := seal(l.box, dir, b)
	if e != nil {
		return e
	}
	f, e := os.CreateTemp(dir, ".pending-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	_, e = f.Write(ciphertext)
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

func (l *Lease) Finish() error {
	r := l.state
	if l.file == nil || !r.Staged {
		return ErrState
	}
	r.Staged = false
	if e := l.save(r); e != nil {
		return e
	}
	l.state = r
	return nil
}
func (l *Lease) Commit(s Snapshot) error {
	if e := l.Stage(s); e != nil {
		return e
	}
	return l.Finish()
}
