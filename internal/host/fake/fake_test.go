package fake

import (
	"errors"
	"fmt"
	"testing"

	"github.com/Y4NN777/7codagents-orch/internal/host"
	"github.com/Y4NN777/7codagents-orch/internal/host/hosttest"
)

func spec(scenario string) host.LaunchSpec {
	return host.LaunchSpec{
		AssignmentID: "A-001",
		MissionID:    "M-001",
		Workspace:    "ws-001",
		Argv:         []string{"fake-agent", "--noop"},
		Scenario:     scenario,
	}
}

func TestProbeIsHonestAboutResume(t *testing.T) {
	caps := New(nil).Probe()
	if caps.Host != "fake" {
		t.Fatalf("host = %q", caps.Host)
	}
	if caps.Resume != host.Unsupported {
		t.Fatalf("resume = %q, want unsupported", caps.Resume)
	}
	for _, c := range []struct {
		name string
		got  host.Enforcement
	}{
		{"launch", caps.Launch},
		{"stop", caps.Stop},
		{"event_stream", caps.EventStream},
	} {
		if c.got != host.Enforced {
			t.Errorf("%s = %q, want enforced", c.name, c.got)
		}
	}
}

func TestStartSuccessEvents(t *testing.T) {
	h := New(nil)
	handle, stream, err := h.Start(spec(ScenarioSuccess))
	if err != nil {
		t.Fatal(err)
	}
	events := hosttest.Collect(t, stream)
	if handle.RunID != "run-001" || handle.Attempt != 1 || handle.Host != "fake" {
		t.Fatalf("handle = %+v", handle)
	}
	wantTypes := []string{"run.started", "run.output", "run.terminated"}
	if len(events) != len(wantTypes) {
		t.Fatalf("got %d events, want %d", len(events), len(wantTypes))
	}
	for i, want := range wantTypes {
		if events[i].Type != want {
			t.Errorf("event %d type = %q, want %q", i, events[i].Type, want)
		}
		if events[i].Sequence != int64(i+1) {
			t.Errorf("event %d sequence = %d, want %d", i, events[i].Sequence, i+1)
		}
		if events[i].EventID != eventID(i+1) {
			t.Errorf("event %d id = %q, want %q", i, events[i].EventID, eventID(i+1))
		}
		if events[i].MissionID != "M-001" || events[i].RunID != handle.RunID {
			t.Errorf("event %d identity = %q/%q", i, events[i].MissionID, events[i].RunID)
		}
	}
}

func TestScenariosTerminateDifferently(t *testing.T) {
	cases := []struct {
		scenario   string
		lastType   string
		payloadKey string
	}{
		{ScenarioSuccess, "run.terminated", "exit_code"},
		{ScenarioFailure, "run.terminated", "exit_code"},
		{ScenarioCrash, "run.terminated", "crash"},
		{ScenarioTimeout, "run.terminated", "timeout"},
	}
	for _, tc := range cases {
		t.Run(tc.scenario, func(t *testing.T) {
			_, stream, err := New(nil).Start(spec(tc.scenario))
			if err != nil {
				t.Fatal(err)
			}
			events := hosttest.Collect(t, stream)
			last := events[len(events)-1]
			if last.Type != tc.lastType {
				t.Fatalf("last type = %q", last.Type)
			}
			if _, ok := last.Payload[tc.payloadKey]; !ok {
				t.Fatalf("payload missing %q: %v", tc.payloadKey, last.Payload)
			}
		})
	}
}

func TestUnknownScenarioIsRejected(t *testing.T) {
	_, _, err := New(nil).Start(spec("party"))
	if !errors.Is(err, host.ErrInvalidSpec) {
		t.Fatalf("err = %v, want ErrInvalidSpec", err)
	}
}

func TestMissingSpecFieldsAreRejected(t *testing.T) {
	_, _, err := New(nil).Start(host.LaunchSpec{Scenario: ScenarioSuccess})
	if !errors.Is(err, host.ErrInvalidSpec) {
		t.Fatalf("err = %v, want ErrInvalidSpec", err)
	}
}

func TestResumeIsUnsupported(t *testing.T) {
	_, _, err := New(nil).Resume(host.ResumeSpec{RunID: "run-001"})
	if !errors.Is(err, host.ErrUnsupported) {
		t.Fatalf("err = %v, want ErrUnsupported", err)
	}
}

func TestStopTracksKnownRuns(t *testing.T) {
	h := New(nil)
	handle, _, err := h.Start(spec(ScenarioSuccess))
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Stop(handle); err != nil {
		t.Fatalf("stop known run: %v", err)
	}
	if err := h.Stop(host.RunHandle{RunID: "run-999"}); !errors.Is(err, host.ErrUnknownRun) {
		t.Fatalf("stop unknown run err = %v", err)
	}
}

func TestStartIsDeterministic(t *testing.T) {
	first, _, err := New(nil).Start(spec(ScenarioSuccess))
	if err != nil {
		t.Fatal(err)
	}
	second, _, err := New(nil).Start(spec(ScenarioSuccess))
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("handles differ: %+v vs %+v", first, second)
	}
}

func eventID(seq int) string {
	return fmt.Sprintf("evt-%06d", seq)
}

func TestFakeConformance(t *testing.T) {
	hosttest.Run(t, hosttest.Factory{
		New: func(t *testing.T) host.Host { return New(nil) },
		ValidSpec: func(t *testing.T) host.LaunchSpec {
			return host.LaunchSpec{
				AssignmentID: "A-001",
				MissionID:    "M-001",
				Workspace:    "ws-001",
				Argv:         []string{"fake-agent"},
				Scenario:     ScenarioSuccess,
			}
		},
		InvalidSpec: func(t *testing.T) host.LaunchSpec {
			return host.LaunchSpec{MissionID: "M-001", Scenario: ScenarioSuccess}
		},
	})
}
