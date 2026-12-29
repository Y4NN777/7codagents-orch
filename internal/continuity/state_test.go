package continuity

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestRestart(t *testing.T) {
	dir := t.TempDir()
	if e := os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	work := t.TempDir()
	key := Key{"codex", "M", "release", "model", work}
	a, e := Begin(dir, key, 0, "base")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = Begin(dir, key, 0, "base"); e == nil {
		t.Fatal("concurrent")
	}
	if e = a.Commit(Snapshot{Session: "one", Context: []byte("cp"), Rollout: []byte("private"), Artifact: "edited", Used: 42}); e != nil {
		t.Fatal(e)
	}
	a.Close()
	for _, bad := range []Key{{"claude-code", "M", "release", "model", work}, {"codex", "N", "release", "model", work}} {
		if _, e = Begin(dir, bad, 1, "edited"); e == nil {
			t.Fatal("foreign state")
		}
	}
	if _, e = Begin(dir, key, 1, "drift"); e == nil {
		t.Fatal("changed workspace")
	}
	if _, e = Begin(dir, key, 0, "edited"); e == nil {
		t.Fatal("old generation")
	}
	b, e := Begin(dir, key, 1, "edited")
	if e != nil || b.Previous.Used != 42 {
		t.Fatal(e)
	}
	b.Close()
	if _, e = Begin(dir, key, 1, "edited"); e == nil {
		t.Fatal("crash replay")
	}
	if e = os.WriteFile(filepath.Join(dir, "state"), []byte("{}"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = Begin(dir, key, 0, "base"); e == nil {
		t.Fatal("corrupt state")
	}
}

func TestWorkerVisibleState(t *testing.T) {
	root := t.TempDir()
	d := filepath.Join(root, "private")
	if e := os.Mkdir(d, 0700); e != nil {
		t.Fatal(e)
	}
	key := Key{"codex", "M", "release", "model", root}
	if l, e := Begin(d, key, 0, "base"); e == nil {
		l.Close()
		t.Fatal("checkpoint exposed under workspace")
	}
}

func TestInterruptedTurn(t *testing.T) {
	if d := os.Getenv("ORCH_TEST_RESERVED_DIR"); d != "" {
		key := Key{"codex", "M", "release", "model", os.Getenv("ORCH_TEST_WORK")}
		if _, e := Begin(d, key, 0, "base"); e != nil {
			os.Exit(4)
		}
		// Exit without Commit or Close to mimic a controller lost after reservation.
		os.Exit(9)
	}
	d, work := t.TempDir(), t.TempDir()
	if e := os.Chmod(d, 0700); e != nil {
		t.Fatal(e)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestInterruptedTurn$")
	cmd.Env = append(os.Environ(), "ORCH_TEST_RESERVED_DIR="+d, "ORCH_TEST_WORK="+work)
	err := cmd.Run()
	if ex, ok := err.(*exec.ExitError); !ok || ex.ExitCode() != 9 {
		t.Fatal(err)
	}
	if l, e := Begin(d, Key{"codex", "M", "release", "model", work}, 0, "base"); e == nil {
		l.Close()
		t.Fatal("lost reservation")
	}
}
