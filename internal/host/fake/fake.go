// Package fake is a deterministic, side-effect-free execution host used for
// P0 tests before any real Claude/Codex call. It produces normalized events for
// a fixed set of scenarios and never executes untrusted build/test code.
package fake

import (
	"fmt"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/host"
)

// Scenario names accepted by Start.
const (
	ScenarioSuccess = "success"
	ScenarioFailure = "failure"
	ScenarioCrash   = "crash"
	ScenarioTimeout = "timeout"
)

// Host is an in-memory host adapter. It is safe for sequential use only;
// concurrency and process supervision belong to the execution supervisor.
type Host struct {
	now      func() time.Time
	prefix   string
	runSeq   int
	eventSeq int64
	runs     map[string]host.RunHandle
}

// New returns a fake host. now may be nil, in which case a fixed timestamp is
// used so that events are byte-for-byte deterministic in tests.
func New(now func() time.Time) *Host {
	if now == nil {
		now = func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }
	}
	return &Host{
		now:      now,
		prefix:   "evt",
		eventSeq: 1,
		runs:     make(map[string]host.RunHandle),
	}
}

func (h *Host) Probe() host.Capabilities {
	return host.Capabilities{
		Host:        "fake",
		Version:     "0.1.0",
		Launch:      host.Enforced, // deterministic within this adapter only
		Resume:      host.Unsupported,
		Stop:        host.Enforced,
		EventStream: host.Enforced,
	}
}

func (h *Host) Start(spec host.LaunchSpec) (host.RunHandle, <-chan host.Event, error) {
	if spec.MissionID == "" || spec.AssignmentID == "" || len(spec.Argv) == 0 || spec.Prompt != "" {
		return host.RunHandle{}, nil, fmt.Errorf("%w: mission_id, assignment_id and argv are required; prompt is not used", host.ErrInvalidSpec)
	}
	scenario := spec.Scenario
	if scenario == "" {
		scenario = ScenarioSuccess
	}
	if !validScenario(scenario) {
		return host.RunHandle{}, nil, fmt.Errorf("%w: unknown scenario %q", host.ErrInvalidSpec, scenario)
	}
	if spec.Attempt < 0 {
		return host.RunHandle{}, nil, fmt.Errorf("%w: attempt must be positive", host.ErrInvalidSpec)
	}
	runID := spec.RunID
	if runID == "" {
		h.runSeq++
		runID = fmt.Sprintf("run-%03d", h.runSeq)
	}
	if _, exists := h.runs[runID]; exists {
		return host.RunHandle{}, nil, fmt.Errorf("%w: duplicate run id %q", host.ErrInvalidSpec, runID)
	}
	attempt := spec.Attempt
	if attempt == 0 {
		attempt = 1
	}
	handle := host.RunHandle{
		RunID:   runID,
		Attempt: attempt,
		Host:    "fake",
	}
	h.runs[handle.RunID] = handle

	argv := append([]string(nil), spec.Argv...)
	events := []host.Event{
		h.event(spec, handle, 1, host.EventRunStarted, map[string]any{
			"assignment_id": spec.AssignmentID,
			"workspace":     spec.Workspace,
			"argv":          argv,
		}),
	}
	switch scenario {
	case ScenarioSuccess:
		events = append(events,
			h.event(spec, handle, 2, host.EventRunOutput, map[string]any{"stream": "stdout", "text": "fake output"}),
			h.event(spec, handle, 3, host.EventRunTerminated, map[string]any{"outcome": host.OutcomeExited, "exit_code": 0}),
		)
	case ScenarioFailure:
		events = append(events,
			h.event(spec, handle, 2, host.EventRunOutput, map[string]any{"stream": "stderr", "text": "fake failure"}),
			h.event(spec, handle, 3, host.EventRunTerminated, map[string]any{"outcome": host.OutcomeFailed, "exit_code": 1}),
		)
	case ScenarioCrash:
		events = append(events,
			h.event(spec, handle, 2, host.EventRunTerminated, map[string]any{"outcome": host.OutcomeSignaled, "crash": true, "exit_code": -1, "signal": 9}),
		)
	case ScenarioTimeout:
		events = append(events,
			h.event(spec, handle, 2, host.EventRunTerminated, map[string]any{"outcome": host.OutcomeTimedOut, "timeout": true, "exit_code": 124}),
		)
	}
	stream := make(chan host.Event, len(events))
	for _, event := range events {
		stream <- event
	}
	close(stream)
	return handle, stream, nil
}

func (h *Host) Resume(spec host.ResumeSpec) (host.RunHandle, <-chan host.Event, error) {
	return host.RunHandle{}, nil, fmt.Errorf("%w: fake host cannot resume %q", host.ErrUnsupported, spec.RunID)
}

func (h *Host) Stop(handle host.RunHandle) error {
	stored, ok := h.runs[handle.RunID]
	if !ok || stored != handle {
		return fmt.Errorf("%w: %q", host.ErrUnknownRun, handle.RunID)
	}
	return nil
}

func validScenario(s string) bool {
	switch s {
	case ScenarioSuccess, ScenarioFailure, ScenarioCrash, ScenarioTimeout:
		return true
	}
	return false
}

func (h *Host) event(spec host.LaunchSpec, handle host.RunHandle, sequence int64, typ string, payload map[string]any) host.Event {
	event := host.Event{
		SchemaVersion: "1",
		EventID:       fmt.Sprintf("%s-%06d", h.prefix, h.eventSeq),
		MissionID:     spec.MissionID,
		RunID:         handle.RunID,
		Attempt:       handle.Attempt,
		Sequence:      sequence,
		Timestamp:     h.now(),
		Source:        "host.fake",
		Type:          typ,
		Payload:       payload,
	}
	h.eventSeq++
	return event
}
