// Package hosttest contains reusable conformance checks for host adapters. It
// is imported only by tests and adapters' test packages.
package hosttest

import (
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/host"
)

// Factory builds an isolated adapter instance and a launch spec it accepts.
// Invalid must return a spec the adapter rejects with host.ErrInvalidSpec.
type Factory struct {
	New         func(t *testing.T) host.Host
	ValidSpec   func(t *testing.T) host.LaunchSpec
	InvalidSpec func(t *testing.T) host.LaunchSpec
}

var eventTypePattern = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$`)

// Run applies the adapter-independent host contract. Tests that need to wait
// for a completed launch drain the event stream, so adapters must terminate
// their valid spec without an external Stop.
func Run(t *testing.T, f Factory) {
	t.Helper()

	t.Run("probe", func(t *testing.T) {
		caps := f.New(t).Probe()
		if caps.Host == "" || caps.Version == "" {
			t.Fatalf("capabilities need host and version: %+v", caps)
		}
		for _, field := range []struct {
			name string
			got  host.Enforcement
		}{
			{"launch", caps.Launch},
			{"resume", caps.Resume},
			{"stop", caps.Stop},
			{"event_stream", caps.EventStream},
		} {
			assertEnforcement(t, field.name, field.got)
		}
		if caps.Launch == host.Unsupported {
			t.Fatal("launch is unsupported")
		}
		if caps.Stop == host.Unsupported {
			t.Fatal("stop is unsupported")
		}
		if caps.EventStream == host.Unsupported {
			t.Fatal("event_stream is unsupported")
		}
	})

	t.Run("invalid_spec", func(t *testing.T) {
		h := f.New(t)
		handle, stream, err := h.Start(f.InvalidSpec(t))
		if !errors.Is(err, host.ErrInvalidSpec) {
			t.Fatalf("Start error = %v, want ErrInvalidSpec", err)
		}
		if handle != (host.RunHandle{}) || stream != nil {
			t.Fatalf("rejected Start returned handle=%+v stream=%v", handle, stream)
		}
	})

	t.Run("unknown_stop", func(t *testing.T) {
		err := f.New(t).Stop(host.RunHandle{RunID: "missing-run", Attempt: 1})
		if !errors.Is(err, host.ErrUnknownRun) {
			t.Fatalf("Stop error = %v, want ErrUnknownRun", err)
		}
	})

	t.Run("launch_stream_stop", func(t *testing.T) {
		h := f.New(t)
		caps := h.Probe()
		spec := f.ValidSpec(t)
		handle, stream, err := h.Start(spec)
		if err != nil {
			t.Fatal(err)
		}
		if stream == nil {
			t.Fatal("Start returned a nil event stream")
		}
		if handle.RunID == "" || handle.Attempt < 1 || handle.Host != caps.Host {
			t.Fatalf("handle = %+v, capabilities host %q", handle, caps.Host)
		}
		events := Collect(t, stream)
		validateEvents(t, spec, handle, caps, events)
		if err := h.Stop(handle); err != nil {
			t.Fatalf("Stop after termination: %v", err)
		}
		wrongAttempt := handle
		wrongAttempt.Attempt++
		if err := h.Stop(wrongAttempt); !errors.Is(err, host.ErrUnknownRun) {
			t.Fatalf("Stop with wrong attempt error = %v, want ErrUnknownRun", err)
		}
		wrongHost := handle
		wrongHost.Host = "other-host"
		if err := h.Stop(wrongHost); !errors.Is(err, host.ErrUnknownRun) {
			t.Fatalf("Stop with wrong host error = %v, want ErrUnknownRun", err)
		}
	})

	t.Run("stalled_consumer_stop", func(t *testing.T) {
		h := f.New(t)
		caps := h.Probe()
		spec := f.ValidSpec(t)
		handle, stream, err := h.Start(spec)
		if err != nil {
			t.Fatal(err)
		}
		if stream == nil {
			t.Fatal("Start returned a nil event stream")
		}
		wrongAttempt := handle
		wrongAttempt.Attempt++
		if err := h.Stop(wrongAttempt); !errors.Is(err, host.ErrUnknownRun) {
			t.Fatalf("Stop with wrong active attempt error = %v, want ErrUnknownRun", err)
		}
		stopped := make(chan error, 1)
		go func() { stopped <- h.Stop(handle) }()
		select {
		case err := <-stopped:
			if err != nil {
				t.Fatalf("Stop while stream not drained: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("Stop blocked while event stream was not drained")
		}
		events := Collect(t, stream)
		validateEvents(t, spec, handle, caps, events)
		if err := h.Stop(handle); err != nil {
			t.Fatalf("Stop after drained termination: %v", err)
		}
	})

	t.Run("resume_contract", func(t *testing.T) {
		h := f.New(t)
		caps := h.Probe()
		handle, stream, err := h.Resume(host.ResumeSpec{RunID: "missing-run"})
		if caps.Resume == host.Unsupported {
			if !errors.Is(err, host.ErrUnsupported) {
				t.Fatalf("Resume error = %v, want ErrUnsupported", err)
			}
			if handle != (host.RunHandle{}) || stream != nil {
				t.Fatalf("unsupported Resume returned handle=%+v stream=%v", handle, stream)
			}
			return
		}
		// Adapters that claim resume support must run their own successful and
		// failing resume scenarios. The generic suite only checks that an
		// unsupported result is not silently reported as enforced.
		if errors.Is(err, host.ErrUnsupported) {
			t.Fatalf("capabilities claim resume %q but Resume returned ErrUnsupported", caps.Resume)
		}
	})
}

// Collect drains a host event stream, failing the test if it does not close.
func Collect(t *testing.T, stream <-chan host.Event) []host.Event {
	t.Helper()
	done := make(chan []host.Event, 1)
	go func() {
		var events []host.Event
		for event := range stream {
			events = append(events, event)
		}
		done <- events
	}()
	select {
	case events := <-done:
		return events
	case <-time.After(15 * time.Second):
		t.Fatal("timed out draining host event stream")
		return nil
	}
}

func validateEvents(t *testing.T, spec host.LaunchSpec, handle host.RunHandle, caps host.Capabilities, events []host.Event) {
	t.Helper()
	if len(events) < 2 {
		t.Fatalf("got %d events, want at least run.started and run.terminated", len(events))
	}
	if events[0].Type != host.EventRunStarted {
		t.Fatalf("first event = %q, want %q", events[0].Type, host.EventRunStarted)
	}
	terminated := 0
	seenIDs := make(map[string]bool, len(events))
	var previous int64
	for i, event := range events {
		if event.SchemaVersion != "1" {
			t.Errorf("event %d schema_version = %q", i, event.SchemaVersion)
		}
		if event.EventID == "" || seenIDs[event.EventID] {
			t.Errorf("event %d id = %q (empty or duplicate)", i, event.EventID)
		}
		seenIDs[event.EventID] = true
		if event.MissionID != spec.MissionID {
			t.Errorf("event %d mission = %q, want %q", i, event.MissionID, spec.MissionID)
		}
		if event.RunID != handle.RunID || event.Attempt != handle.Attempt {
			t.Errorf("event %d identity = %q/%d, want %q/%d", i, event.RunID, event.Attempt, handle.RunID, handle.Attempt)
		}
		if event.Sequence <= previous {
			t.Errorf("event %d sequence = %d, previous %d", i, event.Sequence, previous)
		}
		previous = event.Sequence
		if event.Timestamp.IsZero() {
			t.Errorf("event %d has zero timestamp", i)
		}
		if event.Source == "" {
			t.Errorf("event %d has empty source", i)
		}
		if !eventTypePattern.MatchString(event.Type) {
			t.Errorf("event %d type %q does not match schema pattern", i, event.Type)
		}
		if event.Type == host.EventRunTerminated {
			terminated++
			if i != len(events)-1 {
				t.Errorf("run.terminated at %d is not the final event", i)
			}
			if event.Payload == nil {
				t.Errorf("run.terminated has no payload")
			} else if outcome, _ := event.Payload["outcome"].(string); !host.ValidOutcome(outcome) {
				t.Errorf("run.terminated outcome = %q, want a canonical outcome", outcome)
			}
		}
	}
	if terminated != 1 {
		t.Fatalf("got %d run.terminated events, want 1", terminated)
	}
	if caps.EventStream != host.Enforced && caps.EventStream != host.Advisory {
		t.Errorf("event_stream = %q", caps.EventStream)
	}
}

func assertEnforcement(t *testing.T, name string, value host.Enforcement) {
	t.Helper()
	switch value {
	case host.Enforced, host.Advisory, host.Unsupported:
	default:
		t.Errorf("%s = %q is not a known enforcement", name, value)
	}
}
