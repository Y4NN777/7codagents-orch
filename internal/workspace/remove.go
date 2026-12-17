package workspace

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Remove deletes a workspace created by Materialize. It refuses any directory
// without the marker and a .git directory, so a mistaken path cannot delete
// arbitrary user data.
func (w Workspace) Remove() error {
	if w.Root == "" {
		return ErrNotWorkspace
	}
	root, err := filepath.Abs(w.Root)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrNotWorkspace, err)
	}
	if root == string(os.PathSeparator) {
		return fmt.Errorf("%w: refusing to remove %s", ErrNotWorkspace, root)
	}
	info, err := os.Lstat(root)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrNotWorkspace, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("%w: %s is not a directory", ErrNotWorkspace, root)
	}
	markerPath := filepath.Join(root, MarkerName)
	markerInfo, err := os.Lstat(markerPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%w: %s missing %s", ErrNotWorkspace, root, MarkerName)
		}
		return err
	}
	if !markerInfo.Mode().IsRegular() {
		return fmt.Errorf("%w: %s is not a regular marker file", ErrNotWorkspace, markerPath)
	}
	marker, err := os.ReadFile(markerPath)
	if err != nil {
		return err
	}
	if !bytes.HasPrefix(marker, []byte(markerHeader)) {
		return fmt.Errorf("%w: %s has an unrecognised marker", ErrNotWorkspace, root)
	}
	gitInfo, err := os.Lstat(filepath.Join(root, ".git"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%w: %s missing .git", ErrNotWorkspace, root)
		}
		return err
	}
	if !gitInfo.IsDir() {
		return fmt.Errorf("%w: %s/.git is not a directory", ErrNotWorkspace, root)
	}
	return os.RemoveAll(root)
}
