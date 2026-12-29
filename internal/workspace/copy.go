package workspace

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

// Copy errors. Callers match them with errors.Is.
var (
	ErrSymlink         = errors.New("symlink in source tree")
	ErrUnsupportedFile = errors.New("unsupported file type in source tree")
	ErrReservedName    = errors.New("reserved name in source tree")
)

// CopyTree copies src into a new dest. Directory modes are normalised to 0755,
// regular file modes are preserved, a .git directory is skipped and symlinks
// or special files are rejected: a copied workspace must not escape its root.
// On error the partial destination is removed.
func CopyTree(src, dest string) error {
	return copyTree(src, dest, false)
}

// CopyArtifact excludes controller metadata when copying an existing workspace.
func CopyArtifact(src, dest string) error { return copyTree(src, dest, true) }

func copyTree(src, dest string, artifact bool) error {
	srcAbs, destAbs, err := ValidatePaths(src, dest)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(destAbs, 0o755); err != nil {
		return err
	}
	if err := os.Chmod(destAbs, 0o755); err != nil {
		os.RemoveAll(destAbs)
		return err
	}
	err = filepath.WalkDir(srcAbs, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(srcAbs, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		if artifact && artifactMetadata(rel) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if rel == ".orch" || rel == MarkerName {
			return fmt.Errorf("%w: %w: %s", ErrInvalidSource, ErrReservedName, rel)
		}
		if artifact && entry.Name() == ".git" {
			return ErrReservedName
		}
		if entry.IsDir() && entry.Name() == ".git" {
			return fs.SkipDir
		}
		target := filepath.Join(destAbs, rel)
		info, err := entry.Info()
		if err != nil {
			return err
		}
		switch {
		case entry.IsDir():
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			return os.Chmod(target, 0o755)
		case info.Mode()&fs.ModeSymlink != 0:
			return fmt.Errorf("%w: %s", ErrSymlink, rel)
		case info.Mode().IsRegular():
			return copyFile(path, target)
		default:
			return fmt.Errorf("%w: %s (%s)", ErrUnsupportedFile, rel, info.Mode().Type())
		}
	})
	if err != nil {
		os.RemoveAll(destAbs)
		return err
	}
	return nil
}

func copyFile(src, dest string) error {
	in, err := os.OpenFile(src, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		if errors.Is(err, syscall.ELOOP) {
			return fmt.Errorf("%w: %s", ErrSymlink, src)
		}
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		if info.Mode()&fs.ModeSymlink != 0 {
			return fmt.Errorf("%w: %s", ErrSymlink, src)
		}
		return fmt.Errorf("%w: %s (%s)", ErrUnsupportedFile, src, info.Mode().Type())
	}
	perm := info.Mode().Perm()
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	if err := out.Chmod(perm); err != nil {
		out.Close()
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
