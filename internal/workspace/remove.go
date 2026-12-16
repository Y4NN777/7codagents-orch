package workspace

import (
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
	for _, required := range []string{MarkerName, ".git"} {
		if _, err := os.Lstat(filepath.Join(root, required)); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("%w: %s missing %s", ErrNotWorkspace, root, required)
			}
			return err
		}
	}
	return os.RemoveAll(root)
}
