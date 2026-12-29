package codex_test

import (
	"github.com/Y4NN777/7codagents-orch/internal/host/hosttest"
	"testing"
)

func TestPersistRollout(t *testing.T) {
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
