package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCopyTreePreservesContentAndModes(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "source")
	if err := os.MkdirAll(filepath.Join(src, "tests"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "greet.sh"), []byte("#!/bin/sh\necho hi\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "tests", "acceptance.sh"), []byte("true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(src, ".git", "objects"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	dest := filepath.Join(base, "dest")
	if err := CopyTree(src, dest); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dest, "greet.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "#!/bin/sh\necho hi\n" {
		t.Fatalf("content = %q", data)
	}
	info, err := os.Stat(filepath.Join(dest, "greet.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Fatalf("mode = %v", info.Mode().Perm())
	}
	if _, err := os.Stat(filepath.Join(dest, ".git")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf(".git should be skipped, err = %v", err)
	}
}

func TestCopyTreeRejectsReservedRootNames(t *testing.T) {
	for _, name := range []string{".orch", MarkerName} {
		t.Run(name, func(t *testing.T) {
			base := t.TempDir()
			src := filepath.Join(base, "source")
			if err := os.MkdirAll(filepath.Join(src, "sub"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(src, "sub", name), []byte("nested is allowed"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(src, name), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
			dest := filepath.Join(base, "dest")
			err := CopyTree(src, dest)
			if !errors.Is(err, ErrReservedName) || !errors.Is(err, ErrInvalidSource) {
				t.Fatalf("error = %v, want ErrReservedName and ErrInvalidSource", err)
			}
			if _, statErr := os.Stat(dest); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("partial destination left behind: %v", statErr)
			}
		})
	}
}

func TestCopyTreeAllowsNestedReservedNames(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "source")
	if err := os.MkdirAll(filepath.Join(src, "sub", ".orch"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "sub", ".orch", "data"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(base, "dest")
	if err := CopyTree(src, dest); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(dest, "sub", ".orch", "data")); err != nil || string(data) != "ok" {
		t.Fatalf("nested reserved name not copied: %q, %v", data, err)
	}
}

func TestCopyTreeRejectsSymlinkAndCleansUp(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "source")
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/passwd", filepath.Join(src, "escape")); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	dest := filepath.Join(base, "dest")
	err := CopyTree(src, dest)
	if !errors.Is(err, ErrSymlink) {
		t.Fatalf("error = %v", err)
	}
	if _, statErr := os.Stat(dest); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("partial destination left behind: %v", statErr)
	}
}
