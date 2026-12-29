// Package continuity reserves a native turn before dispatch and atomically
// records confirmed state outside the worker's workspace. The directory must
// be trusted, controller-owned and inaccessible to the worker.
package continuity

import (
	"bytes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"

	"io"
	"os"
	"path/filepath"
	"syscall"

	"github.com/Y4NN777/7codagents-orch/internal/workspace"
	"golang.org/x/sys/unix"
)

var ErrState = errors.New("restart state unavailable, stale or awaiting reconciliation")

type Key struct{ Provider, Mission, Assignment, Model, Workspace string }
type Snapshot struct {
	Session, Artifact string
	Context, Rollout  []byte
	Used              int
}
type record struct {
	Attempt, Before            string
	Staged                     bool
	Version, Owner, Generation int
	Key                        Key
	Pending                    bool
	Previous                   Snapshot
}
type Lease struct {
	prepared  bool
	Recovered bool
	Previous  Snapshot
	file      *os.File
	state     record
	box       cipher.AEAD
}

func (l *Lease) Close() {
	clear(l.Previous.Rollout)
	clear(l.Previous.Context)
	clear(l.state.Previous.Rollout)
	clear(l.state.Previous.Context)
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
	l, e := Prepare(dir, k, generation, artifact)
	if e != nil {
		return nil, e
	}
	if e = l.Reserve(); e != nil {
		l.Close()
		return nil, e
	}
	return l, nil
}

// Prepare locks and validates the previous turn without publishing a new
// dispatch. A rejected SQLite transaction can close it without consuming it.
func Prepare(dir string, k Key, generation int, artifact string) (*Lease, error) {
	return acquire(dir, k, generation, artifact, nil, "")
}

// Reserve must succeed after the SQLite attempt opens and before host I/O.
func (l *Lease) Reserve() error {
	if l.file == nil || !l.prepared {
		return ErrState
	}
	l.prepared = false
	r := l.state
	r.Pending = true
	if e := l.save(r); e != nil {
		return e
	}
	l.state = r
	return nil
}

// Receipt is supplied only by a trusted independent supervisor after checking
// the provider terminal event and the task's full acceptance criteria.
type Receipt struct {
	Operation, Before  string
	Terminal, Verified bool
	Result             Snapshot
}

func (l *Lease) Operation() string { return l.state.Attempt }

// Reconcile consumes a late receipt without dispatching another operation.
func Reconcile(dir string, k Key, generation int, r Receipt) error {
	if !r.Terminal || !r.Verified || r.Operation == "" {
		return ErrState
	}
	l, e := acquire(dir, k, generation, r.Before, &r, "")
	if e != nil {
		return e
	}
	defer l.Close()
	digest, e := workspace.ArtifactDigest(k.Workspace)
	if e != nil || digest != r.Result.Artifact {
		return ErrState
	}
	return l.Commit(r.Result)
}

// OpenStaged locks a terminal snapshot without allocating a new operation.
// The caller must match the controller's records before calling Finish.
func OpenStaged(dir string, k Key, generation int, artifact, operation string) (*Lease, error) {
	if operation == "" || generation < 1 {
		return nil, ErrState
	}
	return acquire(dir, k, generation, artifact, nil, operation)
}

func acquire(dir string, k Key, generation int, artifact string, receipt *Receipt, staged string) (*Lease, error) {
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
		if e != nil || json.Unmarshal(b, &saved) != nil || saved.Version != 2 || saved.Owner != state.Owner || saved.Key != k {
			return nil, ErrState
		}
		if receipt == nil && (saved.Pending || saved.Previous.Artifact != artifact || !valid(k, saved.Previous)) {
			return nil, ErrState
		}
		state = saved
	} else if !os.IsNotExist(e) {
		return nil, ErrState
	}
	if state.Generation != generation {
		return nil, ErrState
	}
	if staged != "" {
		if !state.Staged || state.Attempt != staged {
			return nil, ErrState
		}
		ok = true
		return &Lease{box: box, state: state, file: d, Previous: state.Previous, Recovered: true}, nil
	}
	if receipt != nil {
		if !state.Pending || state.Attempt != receipt.Operation || state.Before != artifact {
			return nil, ErrState
		}
		ok = true
		return &Lease{box: box, state: state, file: d, Previous: state.Previous}, nil
	}
	var nonce [16]byte
	if _, e = rand.Read(nonce[:]); e != nil {
		return nil, ErrState
	}
	state.Attempt = hex.EncodeToString(nonce[:])
	state.Before = artifact
	recovered := state.Staged
	state.Staged = false
	l := &Lease{prepared: true, Recovered: recovered, box: box, state: state, file: d, Previous: state.Previous}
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
	// Finish serializes this record again after the caller has released
	// its sensitive buffers. Retain an owned copy until Close.
	r.Previous.Rollout = bytes.Clone(s.Rollout)
	r.Previous.Context = bytes.Clone(s.Context)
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
