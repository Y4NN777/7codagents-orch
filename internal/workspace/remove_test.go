package workspace

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestRemoveDeletesOwnWorkspace(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	base := t.TempDir()
	src := filepath.Join(base, "source")
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "file.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	ws, err := Materialize(src, filepath.Join(base, "workspace"))
	if err != nil {
		t.Fatal(err)
	}
	if err := ws.Remove(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(ws.Root); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("workspace still exists: %v", err)
	}
	if err := ws.Remove(); !errors.Is(err, ErrNotWorkspace) {
		t.Fatalf("second remove error = %v", err)
	}
}

func TestRemoveRefusesForgedMarkers(t *testing.T) {
	cases := []struct {
		name          string
		marker        string
		gitDir        bool
		markerSymlink bool
	}{
		{"empty marker", "", true, false},
		{"wrong marker", "not an orch workspace\n", true, false},
		{"git is a file", markerHeader + "source: /tmp/s\n", false, false},
		{"marker is a symlink", markerHeader + "source: /tmp/s\n", true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			base := t.TempDir()
			root := filepath.Join(base, "forged")
			if err := os.Mkdir(root, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "keep.txt"), []byte("keep"), 0o644); err != nil {
				t.Fatal(err)
			}
			if tc.markerSymlink {
				target := filepath.Join(base, "target")
				if err := os.WriteFile(target, []byte(tc.marker), 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, filepath.Join(root, MarkerName)); err != nil {
					t.Skipf("symlink unsupported: %v", err)
				}
			} else if err := os.WriteFile(filepath.Join(root, MarkerName), []byte(tc.marker), 0o644); err != nil {
				t.Fatal(err)
			}
			if tc.gitDir {
				if err := os.Mkdir(filepath.Join(root, ".git"), 0o755); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(filepath.Join(root, ".git"), []byte("gitdir: elsewhere\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := (Workspace{Root: root}).Remove(); !errors.Is(err, ErrNotWorkspace) {
				t.Fatalf("error = %v, want %v", err, ErrNotWorkspace)
			}
			if _, err := os.Stat(filepath.Join(root, "keep.txt")); err != nil {
				t.Fatalf("foreign file was removed: %v", err)
			}
		})
	}
}

func TestRemoveRefusesForeignDirectory(t *testing.T) {
	base := t.TempDir()
	plain := filepath.Join(base, "plain")
	if err := os.Mkdir(plain, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plain, "keep.txt"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := (Workspace{Root: plain}).Remove(); !errors.Is(err, ErrNotWorkspace) {
		t.Fatalf("error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(plain, "keep.txt")); err != nil {
		t.Fatalf("foreign file was removed: %v", err)
	}
}
