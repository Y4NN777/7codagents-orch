package workspace

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var revisionPattern = regexp.MustCompile(`^[0-9a-f]{40,64}$`)

func TestMaterializeCreatesCleanBaseline(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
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

	ws, err := Materialize(src, filepath.Join(base, "workspace"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(ws.Root) })
	if !revisionPattern.MatchString(ws.Revision) {
		t.Fatalf("revision = %q", ws.Revision)
	}
	if _, err := os.Stat(filepath.Join(ws.Root, ".git")); err != nil {
		t.Fatalf(".git missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(ws.Root, MarkerName)); err != nil {
		t.Fatalf("marker missing: %v", err)
	}
	cmd := exec.Command("git", "status", "--porcelain")
	cmd.Dir = ws.Root
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(out)) != "" {
		t.Fatalf("workspace dirty: %s", out)
	}
}

func TestMaterializeCleansUpOnFailure(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	base := t.TempDir()
	src := filepath.Join(base, "source")
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/passwd", filepath.Join(src, "escape")); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	dest := filepath.Join(base, "workspace")
	if _, err := Materialize(src, dest); err == nil {
		t.Fatal("expected an error")
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatalf("destination left behind: %v", err)
	}
}
