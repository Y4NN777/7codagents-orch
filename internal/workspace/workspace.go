// Package workspace materialises a disposable Git workspace from a source
// directory. A workspace coordinates files for one run; it is not a sandbox
// and does not isolate processes.
package workspace

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Workspace errors. Callers match them with errors.Is.
var (
	ErrInvalidSource     = errors.New("invalid workspace source")
	ErrDestinationExists = errors.New("workspace destination already exists")
	ErrOverlappingPaths  = errors.New("workspace paths overlap")
)

// ValidatePaths resolves src and dest and rejects unsafe layouts. It does not
// create anything.
func ValidatePaths(src, dest string) (string, string, error) {
	if strings.TrimSpace(src) == "" {
		return "", "", fmt.Errorf("%w: empty source", ErrInvalidSource)
	}
	if strings.TrimSpace(dest) == "" {
		return "", "", fmt.Errorf("%w: empty destination", ErrInvalidSource)
	}
	srcAbs, err := filepath.Abs(src)
	if err != nil {
		return "", "", fmt.Errorf("%w: %v", ErrInvalidSource, err)
	}
	srcInfo, err := os.Lstat(srcAbs)
	if err != nil {
		return "", "", fmt.Errorf("%w: %v", ErrInvalidSource, err)
	}
	if srcInfo.Mode()&os.ModeSymlink != 0 {
		return "", "", fmt.Errorf("%w: source root %s is a symlink", ErrInvalidSource, srcAbs)
	}
	info, err := os.Stat(srcAbs)
	if err != nil {
		return "", "", fmt.Errorf("%w: %v", ErrInvalidSource, err)
	}
	if !info.IsDir() {
		return "", "", fmt.Errorf("%w: %s is not a directory", ErrInvalidSource, srcAbs)
	}
	srcReal, err := filepath.EvalSymlinks(srcAbs)
	if err != nil {
		return "", "", fmt.Errorf("%w: %v", ErrInvalidSource, err)
	}
	destAbs, err := filepath.Abs(dest)
	if err != nil {
		return "", "", fmt.Errorf("%w: %v", ErrInvalidSource, err)
	}
	if _, err := os.Lstat(destAbs); err == nil {
		return "", "", fmt.Errorf("%w: %s", ErrDestinationExists, destAbs)
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", "", fmt.Errorf("inspect destination: %w", err)
	}
	destReal, err := resolveSymlinks(destAbs)
	if err != nil {
		return "", "", fmt.Errorf("resolve destination: %w", err)
	}
	if _, err := os.Lstat(destReal); err == nil {
		return "", "", fmt.Errorf("%w: %s", ErrDestinationExists, destReal)
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", "", fmt.Errorf("inspect destination: %w", err)
	}
	if within(srcReal, destReal) || within(destReal, srcReal) {
		return "", "", fmt.Errorf("%w: %s and %s", ErrOverlappingPaths, srcReal, destReal)
	}
	return srcReal, destReal, nil
}

// resolveSymlinks resolves symlinks in the existing prefix of an absolute
// path and reattaches its missing suffix, so a destination reached through a
// symlinked parent is compared and created at its real location.
func resolveSymlinks(path string) (string, error) {
	cur := path
	var missing []string
	for {
		resolved, err := filepath.EvalSymlinks(cur)
		if err == nil {
			for i := len(missing) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, missing[i])
			}
			return resolved, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", err
		}
		missing = append(missing, filepath.Base(cur))
		cur = parent
	}
}

// within reports whether child is parent or inside parent.
func within(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)))
}
