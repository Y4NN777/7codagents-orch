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
	info, err := os.Stat(srcAbs)
	if err != nil {
		return "", "", fmt.Errorf("%w: %v", ErrInvalidSource, err)
	}
	if !info.IsDir() {
		return "", "", fmt.Errorf("%w: %s is not a directory", ErrInvalidSource, srcAbs)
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
	if within(srcAbs, destAbs) || within(destAbs, srcAbs) {
		return "", "", fmt.Errorf("%w: %s and %s", ErrOverlappingPaths, srcAbs, destAbs)
	}
	return srcAbs, destAbs, nil
}

// within reports whether child is parent or inside parent.
func within(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)))
}
