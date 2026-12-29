package skill

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

type ExportPreview struct {
	Name        string `json:"name"`
	Destination string `json:"destination"`
	Digest      string `json:"digest"`
	Files       []File `json:"files"`
	Approval    string `json:"approval"`
	Applied     bool   `json:"applied"`
}

// Export copies only the active package. Keep profile records, prior
// versions, locks and absolute origin paths out of the portable directory.
func Export(profilePath, name, to, approval string) (ExportPreview, error) {
	var v ExportPreview
	p, close, err := lockProfile(profilePath, name)
	if err != nil {
		return v, err
	}
	defer close()
	h, err := p.history()
	if err != nil {
		return v, err
	}
	if len(h) == 0 || h[len(h)-1].After == "" {
		return v, ErrMissing
	}
	last := h[len(h)-1]
	if last.Actor != os.Geteuid() || last.Locked {
		return v, ErrConflict
	}
	pkg, err := Inspect(p.active)
	if err != nil || pkg.Digest != last.After {
		return v, ErrConflict
	}
	if to == "" {
		return v, ErrInvalid
	}
	parent, err := filepath.Abs(to)
	if err != nil {
		return v, err
	}
	parent, err = filepath.EvalSymlinks(parent)
	if err != nil {
		return v, err
	}
	info, err := os.Stat(parent)
	if err != nil || !info.IsDir() {
		return v, ErrInvalid
	}
	if rel, err := filepath.Rel(p.root, parent); err != nil || filepath.IsLocal(rel) {
		return v, fmt.Errorf("%w: export outside the source profile", ErrConflict)
	}
	dest := filepath.Join(parent, name)
	if _, err := os.Lstat(dest); !os.IsNotExist(err) {
		return v, fmt.Errorf("%w: destination exists or is inaccessible", ErrConflict)
	}
	data, err := json.Marshal([]any{"export", p.root, last, dest})
	if err != nil {
		return v, err
	}
	v = ExportPreview{Name: name, Destination: dest, Digest: pkg.Digest, Files: pkg.Files, Approval: fmt.Sprintf("%x", sha256.Sum256(data))}
	if approval == "" {
		return v, nil
	}
	if approval != v.Approval {
		return ExportPreview{}, ErrConflict
	}
	stage, err := os.MkdirTemp(parent, ".export-")
	if err != nil {
		return ExportPreview{}, err
	}
	defer os.RemoveAll(stage)
	dir := filepath.Join(stage, name)
	if err := materialize(dir, pkg); err != nil {
		return ExportPreview{}, err
	}
	if err := rename(dir, dest, unix.RENAME_NOREPLACE); err != nil {
		return ExportPreview{}, err
	}
	v.Applied = true
	return v, nil
}
