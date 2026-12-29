package skill

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"path"
	"slices"
	"strings"
)

// Both actions operate under the same profile lock. Publish the combined
// package first. A separate approval may then retire the exact contributor.
func (p profile) consolidate(r Request, v *Preview, history []Record) (Package, error) {
	if r.Peer == p.name || r.Peer == "" {
		return Package{}, ErrInvalid
	}
	peer, err := profileAt(p.root, r.Peer)
	if err != nil {
		return Package{}, err
	}
	h, err := peer.history()
	if err != nil {
		return Package{}, err
	}
	if len(h) == 0 || v.Before == "" || v.Pin != "" {
		return Package{}, ErrConflict
	}
	last := h[len(h)-1]
	if last.Actor != v.Actor || last.Locked || last.After == "" || last.Pin != "" {
		return Package{}, ErrConflict
	}
	other, err := Inspect(peer.active)
	if err != nil || other.Digest != last.After {
		return Package{}, ErrConflict
	}
	v.Peer, v.PeerSequence, v.PeerDigest = peer.name, last.Sequence, last.After
	// Both operations require a recoverable snapshot of the affected package.
	if _, _, err := p.candidate(Request{Action: "restore", Version: v.Before}, history); err != nil {
		return Package{}, err
	}
	if r.Action == "archive" {
		if last.Action != "consolidate" || last.Peer != p.name || last.PeerSequence != v.Sequence-1 || last.PeerDigest != v.Before || last.SuiteDigest == "" || last.ApprovalDigest == "" {
			return Package{}, ErrConflict
		}
		v.SuiteDigest, v.Disabled, v.After = last.SuiteDigest, v.Before, ""
		return Package{}, nil
	}
	active, err := Inspect(p.active)
	if err != nil || active.Digest != v.Before {
		return Package{}, ErrConflict
	}
	merged, err := combine(active, other)
	if err != nil {
		return Package{}, err
	}
	report, err := comparePackages(active, merged, r.Suite)
	if err != nil {
		return Package{}, err
	}
	shared, gain := false, false
	for i, c := range r.Suite.Cases {
		if !exercise(i+1, "contributor", other, c).Verified {
			continue
		}
		if exercise(i+1, "previous", active, c).Verified {
			shared = true
		} else {
			gain = true
		}
	}
	if !report.Eligible || !shared || !gain {
		return Package{}, fmt.Errorf("%w: require shared coverage and a new passing contributor case", ErrConflict)
	}
	v.Comparison = &report
	v.SuiteDigest, v.After = report.Suite, merged.Digest
	return merged, nil
}

// Retain the primary header. Only add inert reference files and the body
// of the contributor. Refuse ambiguous file or prerequisite changes.
func combine(a, b Package) (Package, error) {
	if !slices.Equal(a.Tools, b.Tools) || !slices.Equal(a.Env, b.Env) || !slices.Equal(a.Platforms, b.Platforms) {
		return Package{}, ErrConflict
	}
	merged := a
	merged.Files = slices.Clone(a.Files)
	byPath := map[string]File{}
	for i, f := range merged.Files {
		if f.Path == "SKILL.md" {
			text := b.Instructions()
			body := text[separator.FindAllStringIndex(text, 2)[1][1]:]
			f.data = []byte(string(f.data) + "\n\n## " + b.Name + "\n\n" + body)
			f.Size = len(f.data)
			f.Digest = fmt.Sprintf("sha256:%x", sha256.Sum256(f.data))
			merged.Files[i] = f
		}
		byPath[f.Path] = f
	}
	for _, f := range b.Files {
		if f.Path == "SKILL.md" {
			continue
		}
		if prev, ok := byPath[f.Path]; ok {
			if prev.Executable != f.Executable || !bytes.Equal(prev.data, f.data) {
				return Package{}, fmt.Errorf("%w: differing resource %q", ErrConflict, f.Path)
			}
			continue
		}
		if f.Executable || !strings.HasPrefix(f.Path, "references/") {
			return Package{}, ErrConflict
		}
		byPath[f.Path] = f
		merged.Files = append(merged.Files, f)
	}
	dirs := map[string]bool{}
	total := 0
	for _, f := range merged.Files {
		total += f.Size
		if total > maxTotal || f.Size > maxFile {
			return Package{}, ErrInvalid
		}
		for d := path.Dir(f.Path); d != "."; d = path.Dir(d) {
			if _, ok := byPath[d]; ok {
				return Package{}, ErrConflict
			}
			dirs[d] = true
		}
	}
	if len(dirs)+len(merged.Files) > maxEntries {
		return Package{}, ErrInvalid
	}
	slices.SortFunc(merged.Files, func(x, y File) int { return strings.Compare(x.Path, y.Path) })
	merged.Digest = fingerprint(merged.Files)
	return merged, nil
}
