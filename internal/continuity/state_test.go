package continuity

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRestart(t *testing.T) {
	dir := t.TempDir()
	if e := os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	key := Key{"codex", "M", "release", "model", "/work"}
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
	for _, bad := range []Key{{"claude-code", "M", "release", "model", "/work"}, {"codex", "N", "release", "model", "/work"}} {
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
