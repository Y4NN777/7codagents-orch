package main

import (
	"github.com/Y4NN777/7codagents-orch/internal/contextpack"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSessionFixture(t *testing.T) {
	for _, arm := range []string{"full", "focused", "delta"} {
		f, e := newRelease(t.TempDir())
		if e != nil {
			t.Fatal(e)
		}
		var cp *contextpack.Checkpoint
		for i := 0; i < 5; i++ {
			turn, name, want, e := f.compile(i, "gpt-5.6-luna", cp, "sample", i*10000, arm)
			if e != nil || len(turn.Sources)+turn.Reused != 80 || len(turn.Inputs) < 4 || turn.Tokens <= 0 {
				t.Fatal(i, e, turn.Tokens)
			}
			if i > 0 && arm == "delta" && turn.Reused < 79 {
				t.Fatal("delta unexpectedly resends active rows", turn.Reused)
			}
			if i > 0 && arm == "focused" && turn.Reused != records-len(active) {
				t.Fatal(turn.Reused)
			}
			if f.verify(name, want) == nil {
				t.Fatal("unchanged workspace accepted")
			}
			if e = os.WriteFile(filepath.Join(f.work, name), []byte(want), 0644); e != nil {
				t.Fatal(e)
			}
			if e = f.verify(name, want); e != nil {
				t.Fatal(e)
			}
			if arm != "full" {
				cp, e = turn.Confirm("sample")
				if e != nil {
					t.Fatal(e)
				}
			}
		}
	}
}

func TestSessionMismatch(t *testing.T) {
	f, e := newRelease(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	for data, code := range map[string]string{"PENDING\n": "unchanged", "Z02=wrong\n": "line count", strings.Replace(expected(0), value(13, 0), "bogus", 1): "row 2", strings.TrimSuffix(expected(0), "\n"): "final newline"} {
		if e = os.WriteFile(filepath.Join(f.work, "route.conf"), []byte(data), 0644); e != nil {
			t.Fatal(e)
		}
		e = f.verify("route.conf", expected(0))
		if e == nil || !strings.Contains(e.Error(), code) || strings.Contains(e.Error(), "bogus") {
			t.Fatal(code, e)
		}
	}
}

func TestRankedDelta(t *testing.T) {
	f, e := newRelease(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	first, _, _, e := f.compile(0, "gpt-5.6-luna", nil, "", 0, "ranked")
	if e != nil || len(first.Sources) != records {
		t.Fatal(e)
	}
	for i, k := range active {
		if first.Sources[i].ID != region(k) {
			t.Fatal("active row missing from prefix", i)
		}
	}
	cp, e := first.Confirm("confirmed")
	if e != nil {
		t.Fatal(e)
	}
	next, _, _, e := f.compile(1, "gpt-5.6-luna", cp, "confirmed", first.Tokens, "ranked")
	if e != nil || next.Reused != records || len(next.Sources) != 0 {
		t.Fatal(e, next.Reused)
	}
}

func TestArchivedGraphScope(t *testing.T) {
	f, err := newArchivedRelease(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	compile := func(f release) (contextpack.Turn, error) {
		turn, _, _, err := f.compile(0, "gpt-5.6-luna", nil, "", 0, "full")
		return turn, err
	}
	old, err := compile(f)
	if err != nil {
		t.Fatal(err)
	}
	live, err := newRelease(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	current, err := compile(live)
	if err != nil || old.Digest == current.Digest {
		t.Fatal("live graph lost its manifest", err)
	}
	if err := os.WriteFile(filepath.Join(f.work, "go.mod"), []byte("module dispatch\ngo 1.22\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := compile(f); err == nil {
		t.Fatal("changed archive fixture accepted")
	}
}
