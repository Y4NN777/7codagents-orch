package codex_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Y4NN777/7codagents-orch/internal/continuity"
	"github.com/Y4NN777/7codagents-orch/internal/host/hosttest"
)

func TestPersistRollout(t *testing.T) {
	t.Run("direct", func(t *testing.T) { persistRollout(t, false) })
	t.Run("checkpoint", func(t *testing.T) { persistRollout(t, true) })
}

func persistRollout(t *testing.T, checkpoint bool) {
	h := stubHost(t, "local-resume", "TEST_ROLLING=1")
	launch := stubSpec(t)
	launch.RunID = "first"
	_, stream, e := h.Start(launch)
	if e != nil {
		t.Fatal(e)
	}
	hosttest.Collect(t, stream)
	data, e := h.TakeRollout()
	if e != nil {
		t.Fatal(e)
	}
	if _, e = h.TakeRollout(); e == nil {
		t.Fatal("duplicate export")
	}
	if checkpoint {
		keyPath := filepath.Join(t.TempDir(), "restart-key")
		if err := os.WriteFile(keyPath, make([]byte, 32), 0600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("ORCH_RESTART_KEY", keyPath)
		dir := t.TempDir()
		if err := os.Chmod(dir, 0700); err != nil {
			t.Fatal(err)
		}
		key := continuity.Key{Provider: "codex", Mission: launch.MissionID, Assignment: launch.AssignmentID, Workspace: launch.Workspace, Model: "fixture"}
		lease, err := continuity.Begin(dir, key, 0, "before")
		if err != nil {
			t.Fatal(err)
		}
		defer lease.Close()
		if err = lease.Stage(continuity.Snapshot{Session: "thread-stub-1", Artifact: "after", Context: []byte(launch.RunID), Rollout: data}); err != nil {
			t.Fatal(err)
		}
		clear(data)
		if err = lease.Finish(); err != nil {
			t.Fatal(err)
		}
		lease.Close()
		reopened, err := continuity.Prepare(dir, key, 1, "after")
		if err != nil {
			t.Fatal(err)
		}
		defer reopened.Close()
		data = reopened.Previous.Rollout
	}
	next := stubHost(t, "local-resume", "TEST_ROLLING=1")
	if e = next.LoadRollout(data); e != nil {
		t.Fatal(e)
	}
	if e = next.LoadRollout(data); e == nil {
		t.Fatal("overwrite")
	}
	resume := stubResumeSpec(t)
	resume.RunID = "second"
	resume.Workspace = launch.Workspace
	_, stream, e = next.Resume(resume)
	if e != nil {
		t.Fatal(e)
	}
	events := hosttest.Collect(t, stream)
	if events[len(events)-1].Payload["result"] != "success" {
		t.Fatal("lost rollout")
	}
}
