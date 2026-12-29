package continuity

import (
	"bytes"
	"github.com/Y4NN777/7codagents-orch/internal/workspace"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestRestart(t *testing.T) {
	setupRestartKey(t)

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
	setupRestartKey(t)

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
	setupRestartKey(t)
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

func TestPrivateEnvelope(t *testing.T) {
	setupRestartKey(t)

	d := t.TempDir()
	os.Chmod(d, 0700)
	k := Key{"codex", "M", "release", "model", t.TempDir()}
	a, e := Begin(d, k, 0, "base")
	if e != nil {
		t.Fatal(e)
	}
	if e = a.Commit(Snapshot{Session: "sensitive", Artifact: "edited", Context: []byte("cp"), Rollout: []byte("private")}); e != nil {
		t.Fatal(e)
	}
	a.Close()
	p := filepath.Join(d, "state")
	b, e := os.ReadFile(p)
	if e != nil || bytes.Contains(b, []byte("sensitive")) {
		t.Fatal("plaintext checkpoint")
	}
	b[len(b)-1] ^= 1
	if os.WriteFile(p, b, 0600) != nil {
		t.Fatal("write")
	}
	if _, e = Begin(d, k, 1, "edited"); e == nil {
		t.Fatal("tampered ciphertext")
	}
	b[len(b)-1] ^= 1
	if os.WriteFile(p, b, 0600) != nil {
		t.Fatal("restore")
	}
	t.Setenv("ORCH_RESTART_KEY", filepath.Join(t.TempDir(), "missing"))
	if _, e = Begin(d, k, 1, "edited"); e == nil {
		t.Fatal("missing key")
	}
}

func setupRestartKey(t *testing.T) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "key")
	if e := os.WriteFile(p, make([]byte, 32), 0600); e != nil {
		t.Fatal(e)
	}
	t.Setenv("ORCH_RESTART_KEY", p)
}

func TestRecoverReceipt(t *testing.T) {
	setupRestartKey(t)
	d := t.TempDir()
	os.Chmod(d, 0700)
	k := Key{"codex", "M", "release", "model", t.TempDir()}
	l, e := Begin(d, k, 0, "base")
	if e != nil {
		t.Fatal(e)
	}
	s := Snapshot{Session: "session", Artifact: "verified", Context: []byte("cp"), Rollout: []byte("log"), Used: 80}
	if e = l.Stage(s); e != nil {
		t.Fatal(e)
	}
	l.Close()
	if _, e = Begin(d, k, 0, "verified"); e == nil {
		t.Fatal("duplicate")
	}
	if _, e = Begin(d, k, 1, "drift"); e == nil {
		t.Fatal("drift")
	}
	next, e := Begin(d, k, 1, "verified")
	if e != nil {
		t.Fatal(e)
	}
	if !next.Recovered || next.Previous.Used != 80 {
		t.Fatal("lost receipt")
	}
	next.Close()
	if _, e = Begin(d, k, 1, "verified"); e == nil {
		t.Fatal("recovered twice")
	}
}

func TestInterruptedEffect(t *testing.T) {
	setupRestartKey(t)
	d := t.TempDir()
	os.Chmod(d, 0700)
	k := Key{"claude-code", "M", "release", "model", t.TempDir()}
	l, e := Begin(d, k, 0, "before")
	if e != nil {
		t.Fatal(e)
	}
	id := l.Operation()
	l.Close()
	p := filepath.Join(k.Workspace, "effect")
	if e = os.WriteFile(p, []byte("done"), 0600); e != nil {
		t.Fatal(e)
	}
	digest, e := workspace.ArtifactDigest(k.Workspace)
	if e != nil {
		t.Fatal(e)
	}
	receipt := Receipt{Operation: id, Before: "before", Terminal: true, Verified: true, Result: Snapshot{Session: "session", Artifact: digest, Context: []byte("ctx")}}
	for _, change := range []func(*Receipt){
		func(r *Receipt) { r.Operation = "other" },
		func(r *Receipt) { r.Before = "wrong" },
		func(r *Receipt) { r.Verified = false },
		func(r *Receipt) { r.Terminal = false },
		func(r *Receipt) { r.Result.Artifact = "stale" },
	} {
		bad := receipt
		change(&bad)
		if Reconcile(d, k, 0, bad) == nil {
			t.Fatal("unconfirmed effect accepted")
		}
	}
	if e = Reconcile(d, k, 0, receipt); e != nil {
		t.Fatal(e)
	}
	if Reconcile(d, k, 0, receipt) == nil {
		t.Fatal("duplicate")
	}
	next, e := Begin(d, k, 1, digest)
	if e != nil {
		t.Fatal(e)
	}
	defer next.Close()
	if next.Operation() == id || next.Previous.Session != "session" {
		t.Fatal("attempt identity")
	}
}

func TestPrepareWithoutDispatch(t *testing.T) {
	setupRestartKey(t)
	d := t.TempDir()
	os.Chmod(d, 0700)
	k := Key{"claude-code", "M", "task", "model", t.TempDir()}
	a, e := Prepare(d, k, 0, "before")
	if e != nil {
		t.Fatal(e)
	}
	if a.Stage(Snapshot{Session: "one", Artifact: "after", Context: []byte("x")}) == nil {
		t.Fatal("unreserved stage")
	}
	a.Close()
	b, e := Prepare(d, k, 0, "before")
	if e != nil {
		t.Fatal(e)
	}
	if e = b.Reserve(); e != nil {
		t.Fatal(e)
	}
	if b.Reserve() == nil {
		t.Fatal("second reservation")
	}
	b.Close()
	if _, e = Prepare(d, k, 0, "before"); e == nil {
		t.Fatal("blind replay")
	}
}

func TestOpenStaged(t *testing.T) {
	setupRestartKey(t)
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	k := Key{"claude-code", "M", "edit", "model", t.TempDir()}
	l, err := Begin(dir, k, 0, "base")
	if err != nil {
		t.Fatal(err)
	}
	op := l.Operation()
	if err := l.Stage(Snapshot{Session: "one", Artifact: "edited", Context: []byte("run-1")}); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStaged(dir, k, 1, "edited", op); err == nil {
		t.Fatal("concurrent recovery")
	}
	l.Close()
	for _, bad := range []string{"", "wrong"} {
		if _, err := OpenStaged(dir, k, 1, "edited", bad); err == nil {
			t.Fatal("wrong operation")
		}
	}
	if _, err := OpenStaged(dir, k, 1, "other", op); err == nil {
		t.Fatal("drift")
	}
	l, err = OpenStaged(dir, k, 1, "edited", op)
	if err != nil || l.Operation() != op || string(l.Previous.Context) != "run-1" {
		t.Fatal(err)
	}
	if err := l.Reserve(); err == nil {
		t.Fatal("new dispatch from recovery")
	}
	if err := l.Finish(); err != nil {
		t.Fatal(err)
	}
	l.Close()
	if _, err := OpenStaged(dir, k, 1, "edited", op); err == nil {
		t.Fatal("duplicate recovery")
	}
	next, err := Prepare(dir, k, 1, "edited")
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	if next.Operation() == op || next.Recovered {
		t.Fatal("previous operation reused")
	}
}

func TestStageOwnsSnapshotUntilFinish(t *testing.T) {
	setupRestartKey(t)
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	key := Key{"codex", "M", "release", "model", t.TempDir()}
	lease, err := Begin(dir, key, 0, "base")
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	s := Snapshot{Session: "one", Context: []byte("run"), Rollout: []byte("transcript"), Artifact: "edited"}
	if err = lease.Stage(s); err != nil {
		t.Fatal(err)
	}
	// The native adapter wipes the supplied buffer before SQLite settlement.
	clear(s.Rollout)
	clear(s.Context)
	if err = lease.Finish(); err != nil {
		t.Fatal(err)
	}
	lease.Close()
	next, err := Prepare(dir, key, 1, "edited")
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	if string(next.Previous.Rollout) != "transcript" || string(next.Previous.Context) != "run" {
		t.Fatal("finalization overwrote staged bytes")
	}
}
