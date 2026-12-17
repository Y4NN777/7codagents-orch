package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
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

func TestCopyTreePreservesModesDespiteUmask(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "source")
	if err := os.MkdirAll(filepath.Join(src, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeMode := func(path string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}
	writeMode(filepath.Join(src, "rw.txt"), 0o666)
	writeMode(filepath.Join(src, "exec.sh"), 0o777)
	writeMode(filepath.Join(src, "sub", "group.txt"), 0o640)

	for _, mask := range []int{0o077, 0o002} {
		t.Run(os.FileMode(mask).String(), func(t *testing.T) {
			dest := filepath.Join(base, "dest-"+os.FileMode(mask).String())
			old := syscall.Umask(mask)
			err := CopyTree(src, dest)
			syscall.Umask(old)
			if err != nil {
				t.Fatal(err)
			}
			checks := map[string]os.FileMode{
				"rw.txt":                          0o666,
				"exec.sh":                         0o777,
				filepath.Join("sub", "group.txt"): 0o640,
				"sub":                             0o755,
			}
			for name, want := range checks {
				info, err := os.Stat(filepath.Join(dest, name))
				if err != nil {
					t.Fatal(err)
				}
				if info.Mode().Perm() != want {
					t.Fatalf("%s mode = %v, want %v", name, info.Mode().Perm(), want)
				}
			}
		})
	}
}

func TestCopyFileRefusesSymlinkAndSpecialFile(t *testing.T) {
	base := t.TempDir()
	target := filepath.Join(base, "target.txt")
	if err := os.WriteFile(target, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link.txt")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	dest := filepath.Join(base, "dest.txt")
	if err := copyFile(link, dest); !errors.Is(err, ErrSymlink) {
		t.Fatalf("symlink error = %v, want %v", err, ErrSymlink)
	}
	if _, err := os.Stat(dest); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("destination created from symlink: %v", err)
	}
	fifo := filepath.Join(base, "fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skipf("mkfifo unsupported: %v", err)
	}
	if err := copyFile(fifo, filepath.Join(base, "from-fifo.txt")); !errors.Is(err, ErrUnsupportedFile) {
		t.Fatalf("fifo error = %v, want %v", err, ErrUnsupportedFile)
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
