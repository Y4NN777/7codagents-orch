package store

import (
	"testing"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
)

func TestRunOutcomeValid(t *testing.T) {
	for _, o := range []RunOutcome{RunExited, RunFailed, RunTimedOut, RunCancelled, RunSignaled, RunLost} {
		if !o.Valid() {
			t.Errorf("%s should be valid", o)
		}
	}
	if RunOutcome("").Valid() {
		t.Error("empty outcome should be invalid")
	}
	if RunOutcome("crashed").Valid() {
		t.Error("unknown outcome should be invalid")
	}
}

func TestMissionStateFor(t *testing.T) {
	cases := map[RunOutcome]mission.State{
		RunExited:    mission.Verifying,
		RunFailed:    mission.Failed,
		RunTimedOut:  mission.Failed,
		RunSignaled:  mission.Failed,
		RunCancelled: mission.Cancelled,
		RunLost:      mission.Interrupted,
	}
	for outcome, want := range cases {
		got, ok := MissionStateFor(outcome)
		if !ok || got != want {
			t.Errorf("MissionStateFor(%s) = %q, %v; want %q", outcome, got, ok, want)
		}
	}
	if _, ok := MissionStateFor("unknown"); ok {
		t.Error("unknown outcome must not map to a state")
	}
}

func TestAttemptActive(t *testing.T) {
	if !(Attempt{}).Active() {
		t.Error("an attempt without EndedAt is active")
	}
}
