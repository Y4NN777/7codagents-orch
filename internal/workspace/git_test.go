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

func TestMaterializeIgnoresInheritedGitEnvironment(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	base := t.TempDir()
	unrelated := filepath.Join(base, "unrelated")
	if err := os.Mkdir(unrelated, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unrelated, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = unrelated
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-q", "-b", "main")
	run("add", "-A")
	run("commit", "-q", "-m", "initial")
	before := run("rev-parse", "HEAD")

	t.Setenv("GIT_DIR", filepath.Join(unrelated, ".git"))
	t.Setenv("GIT_WORK_TREE", unrelated)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(base, "poison.index"))
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "core.hooksPath")
	t.Setenv("GIT_CONFIG_VALUE_0", filepath.Join(base, "hooks"))

	src := filepath.Join(base, "source")
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "hello.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ws, err := Materialize(src, filepath.Join(base, "workspace"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(ws.Root) })

	if after := run("rev-parse", "HEAD"); after != before {
		t.Fatalf("unrelated repository HEAD changed: %s -> %s", before, after)
	}
	if _, err := os.Stat(filepath.Join(ws.Root, ".git")); err != nil {
		t.Fatalf("workspace has no .git: %v", err)
	}
	if _, err := os.Stat(filepath.Join(unrelated, "hello.txt")); !os.IsNotExist(err) {
		t.Fatalf("source leaked into unrelated repository: %v", err)
	}
}

func TestMaterializeForceAddsIgnoredSourceFiles(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	base := t.TempDir()
	src := filepath.Join(base, "source")
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, ".gitignore"), []byte("*\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "tracked.txt"), []byte("tracked"), 0o644); err != nil {
		t.Fatal(err)
	}
	ws, err := Materialize(src, filepath.Join(base, "workspace"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(ws.Root) })
	cmd := exec.Command("git", "-C", ws.Root, "ls-files")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	files := strings.Fields(string(out))
	for _, want := range []string{".gitignore", "tracked.txt", MarkerName} {
		found := false
		for _, got := range files {
			if got == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("baseline missing %s; files = %v", want, files)
		}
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
