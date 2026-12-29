package skill

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

var ErrConflict = errors.New("skill profile conflict")

type Request struct {
	Peer                                             string
	Instructions                                     string
	Suite                                            Suite
	Evidence                                         string
	Profile, Name, Action, Source, Version, Approval string
}
type Controls struct {
	Locked   bool   `json:"locked"`
	Pin      string `json:"pin,omitempty"`
	Disabled string `json:"disabled,omitempty"`
}

type Record struct {
	Peer           string `json:"peer,omitempty"`
	PeerDigest     string `json:"peer_digest,omitempty"`
	PeerSequence   int    `json:"peer_sequence,omitempty"`
	ApprovalDigest string `json:"approval_digest,omitempty"`
	Instructions   string `json:"instructions,omitempty"`
	Evidence       string `json:"evidence,omitempty"`
	SuiteDigest    string `json:"suite_digest,omitempty"`
	Controls
	Sequence int       `json:"sequence"`
	Action   string    `json:"action"`
	Name     string    `json:"name"`
	Origin   string    `json:"origin"`
	Before   string    `json:"before"`
	After    string    `json:"after"`
	Actor    int       `json:"uid"`
	At       time.Time `json:"at"`
}
type Preview struct {
	Comparison *Evaluation `json:"comparison,omitempty"`
	Record
	Files    []File `json:"files,omitempty"`
	Approval string `json:"approval"`
	Applied  bool   `json:"applied"`
}
type profile struct{ root, active, state, name string }

// Profile and administrative directories are trusted operator storage.
// Serialize cooperating writers on the existing profile, including review.
func lockProfile(path, name string) (profile, func(), error) {
	var p profile
	if path == "" || !validName(name) {
		return p, nil, ErrInvalid
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return p, nil, err
	}
	root, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return p, nil, err
	}
	f, err := openRoot(root)
	if err != nil {
		return p, nil, err
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		f.Close()
		return p, nil, fmt.Errorf("%w: busy profile", ErrConflict)
	}
	p, err = profileAt(root, name)
	if err != nil {
		f.Close()
		return p, nil, err
	}
	return p, func() { f.Close() }, nil
}

// Caller holds the common profile lock across both histories.
func profileAt(root, name string) (profile, error) {
	if !validName(name) {
		return profile{}, ErrInvalid
	}
	p := profile{root: root, name: name, active: filepath.Join(root, "skills", name), state: filepath.Join(root, ".orch-skills", name)}
	for _, dir := range []string{filepath.Dir(p.active), filepath.Dir(p.state), p.state} {
		info, err := os.Lstat(dir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || !info.IsDir() {
			return p, fmt.Errorf("%w: unsafe profile directory", ErrConflict)
		}
	}
	return p, nil
}
func (p profile) revision(n int) string { return filepath.Join(p.state, fmt.Sprintf("%09d", n)) }

func (p profile) history() ([]Record, error) {
	history := []Record{}
	before := ""
	for i := 1; ; i++ {
		dir := p.revision(i)
		info, err := os.Lstat(dir)
		if os.IsNotExist(err) {
			break
		}
		if err != nil || !info.IsDir() {
			return nil, ErrConflict
		}
		b, err := os.ReadFile(filepath.Join(dir, "record.json"))
		if err != nil {
			return nil, err
		}
		var r Record
		if json.Unmarshal(b, &r) != nil || r.Name != p.name || r.Sequence != i || r.Before != before {
			return nil, fmt.Errorf("%w: malformed history", ErrConflict)
		}
		history = append(history, r)
		before = r.After
	}
	return history, nil
}
func History(path, name string) ([]Record, error) {
	p, close, err := lockProfile(path, name)
	if err != nil {
		return nil, err
	}
	defer close()
	return p.history()
}

func activeDigest(path string) (string, error) {
	if _, err := os.Lstat(path); os.IsNotExist(err) {
		return "", nil
	}
	pkg, err := Inspect(path)
	if err != nil {
		return "", fmt.Errorf("%w: unreadable active skill", ErrConflict)
	}
	return pkg.Digest, nil
}

func (p profile) candidate(r Request, history []Record) (Package, string, error) {
	switch r.Action {
	case "install", "update":
		if r.Source == "" || r.Version != "" {
			return Package{}, "", ErrInvalid
		}
		source, err := filepath.Abs(r.Source)
		if err != nil {
			return Package{}, "", err
		}
		pkg, err := Inspect(source)
		if err != nil {
			return Package{}, "", err
		}
		if pkg.Name != p.name {
			return Package{}, "", ErrInvalid
		}
		return pkg, source, nil
	case "restore":
		if r.Source != "" || r.Version == "" {
			return Package{}, "", ErrInvalid
		}
		for _, event := range history {
			if event.After == r.Version {
				pkg, err := Inspect(filepath.Join(p.revision(event.Sequence), "snapshot", p.name))
				if err != nil || pkg.Digest != r.Version {
					return Package{}, "", fmt.Errorf("%w: damaged archive", ErrConflict)
				}
				return pkg, event.Origin, nil
			}
		}
		return Package{}, "", ErrMissing
	case "remove":
		if r.Source != "" || r.Version != "" || len(history) == 0 {
			return Package{}, "", ErrInvalid
		}
		return Package{}, history[len(history)-1].Origin, nil
	default:
		return Package{}, "", ErrInvalid
	}
}

// Change with no approval returns a read-only preview. A repeated request
// must identify the same profile, actor, action, sequence and content.
func Change(r Request) (Preview, error) {
	var v Preview
	promote := r.Action == "promote"
	if promote {
		r.Action = "update"
	}
	p, close, err := lockProfile(r.Profile, r.Name)
	if err != nil {
		return v, err
	}
	defer close()
	history, err := p.history()
	if err != nil {
		return v, err
	}
	current, err := activeDigest(p.active)
	if err != nil {
		return v, err
	}
	var last Record
	if len(history) > 0 {
		last = history[len(history)-1]
	}
	if current != last.After {
		return v, fmt.Errorf("%w: unowned, edited or deleted skill", ErrConflict)
	}
	if len(history) > 0 && last.Actor != os.Geteuid() {
		return v, fmt.Errorf("%w: different profile owner", ErrConflict)
	}
	v.Record = Record{Controls: last.Controls, Sequence: len(history) + 1, Name: p.name, Action: r.Action, Actor: os.Geteuid(), Before: current, After: current, Origin: last.Origin}
	if v.Locked && r.Action != "unlock" {
		return v, fmt.Errorf("%w: skill locked", ErrConflict)
	}
	if r.Action != "restore" && r.Version != "" || r.Action != "install" && r.Action != "update" && r.Source != "" {
		return v, ErrInvalid
	}
	var pkg Package
	switch r.Action {
	case "lock", "unlock":
		if (current == "" && v.Disabled == "") || v.Locked == (r.Action == "lock") {
			return v, ErrConflict
		}
		v.Locked = !v.Locked
	case "pin":
		if current == "" || v.Pin != "" {
			return v, ErrConflict
		}
		v.Pin = current
	case "unpin":
		if v.Pin == "" {
			return v, ErrConflict
		}
		v.Pin = ""
	case "consolidate", "archive":
		pkg, err = p.consolidate(r, &v, history)
		if err != nil {
			return Preview{}, err
		}
	case "disable":
		if current == "" {
			return v, ErrConflict
		}
		v.Disabled = current
		v.After = ""
	default:
		if v.Disabled != "" && r.Action != "enable" {
			return v, fmt.Errorf("%w: enable the archived version first", ErrConflict)
		}
		if r.Action == "enable" {
			if v.Disabled == "" {
				return v, ErrConflict
			}
			r.Action, r.Version = "restore", v.Disabled
			v.Disabled = ""
		}
		if r.Action == "install" && current != "" || (r.Action == "update" || r.Action == "remove") && current == "" {
			return v, ErrConflict
		}
		pkg, v.Origin, err = p.candidate(r, history)
		if err != nil {
			return v, err
		}
		if current == pkg.Digest {
			return v, fmt.Errorf("%w: unchanged skill", ErrConflict)
		}
		if v.Pin != "" && v.Pin != pkg.Digest {
			return v, fmt.Errorf("%w: pinned version", ErrConflict)
		}
		v.After = pkg.Digest
	}
	if promote {
		if !toolPattern.MatchString(r.Evidence) {
			return Preview{}, ErrInvalid
		}
		if r.Instructions != "" {
			active, e := Inspect(p.active)
			if e != nil || active.Digest != current || fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(active.Instructions()))) != r.Instructions || active.Instructions() == pkg.Instructions() {
				return Preview{}, ErrConflict
			}
			v.Instructions = r.Instructions
		}
		report, err := Evaluate(p.active, r.Source, r.Suite)
		if err != nil {
			return Preview{}, err
		}
		if !report.Eligible || report.Previous != current || report.Candidate != pkg.Digest {
			return Preview{}, fmt.Errorf("%w: candidate did not pass matched review", ErrConflict)
		}
		v.Evidence, v.SuiteDigest, v.Action = r.Evidence, report.Suite, "promote"
	}
	v.Files = pkg.Files
	b, err := json.Marshal([]any{p.root, v.Record})
	if err != nil {
		return v, err
	}
	v.Approval = fmt.Sprintf("%x", sha256.Sum256(b))
	if r.Approval == "" {
		return v, nil
	}
	if v.Approval != r.Approval {
		return Preview{}, fmt.Errorf("%w: stale approval", ErrConflict)
	}
	v.ApprovalDigest = v.Approval
	v.At = time.Now().UTC()
	if err := p.activate(v.Record, pkg); err != nil {
		return Preview{}, err
	}
	v.Applied = true
	return v, nil
}

func materialize(dir string, pkg Package) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	for _, file := range pkg.Files {
		path := filepath.Join(dir, file.Path)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		mode := os.FileMode(0600)
		if file.Executable {
			mode = 0700
		}
		if err := os.WriteFile(path, file.data, mode); err != nil {
			return err
		}
	}
	staged, err := Inspect(dir)
	if err != nil || staged.Digest != pkg.Digest {
		return fmt.Errorf("%w: staged digest mismatch", ErrConflict)
	}
	return nil
}

func rename(from, to string, flags uint) error {
	return unix.Renameat2(unix.AT_FDCWD, from, unix.AT_FDCWD, to, flags)
}

// Keep the displaced tree with the record. A failure between exchange and
// publication leaves both trees on disk and blocks further changes on drift.
func (p profile) activate(r Record, pkg Package) error {
	if err := os.MkdirAll(filepath.Dir(p.active), 0700); err != nil {
		return err
	}
	if err := os.MkdirAll(p.state, 0700); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(p.state, ".pending-")
	if err != nil {
		return err
	}
	swapped := false
	defer func() {
		if !swapped {
			os.RemoveAll(tmp)
		}
	}()
	staged := filepath.Join(tmp, "exchange", p.name)
	if err := os.Mkdir(filepath.Dir(staged), 0700); err != nil {
		return err
	}
	if r.After != "" && r.After != r.Before {
		if err := materialize(filepath.Join(tmp, "snapshot", p.name), pkg); err != nil {
			return err
		}
		if err := materialize(staged, pkg); err != nil {
			return err
		}
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(tmp, "record.json"), b, 0600); err != nil {
		return err
	}
	if now, err := activeDigest(p.active); err != nil || now != r.Before {
		return ErrConflict
	}
	if r.After == r.Before {
		return rename(tmp, p.revision(r.Sequence), unix.RENAME_NOREPLACE)
	}
	switch {
	case r.After == "":
		err = rename(p.active, staged, unix.RENAME_NOREPLACE)
	case r.Before == "":
		err = rename(staged, p.active, unix.RENAME_NOREPLACE)
	default:
		err = rename(staged, p.active, unix.RENAME_EXCHANGE)
	}
	if err != nil {
		return err
	}
	swapped = true
	if prior, err := activeDigest(staged); err != nil || prior != r.Before {
		return fmt.Errorf("%w: concurrent edit retained in %s", ErrConflict, tmp)
	}
	if err := rename(tmp, p.revision(r.Sequence), unix.RENAME_NOREPLACE); err != nil {
		return fmt.Errorf("%w: inspect pending transaction %s", ErrConflict, tmp)
	}
	return nil
}
