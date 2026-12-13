// Package host defines the execution-host boundary. Concrete adapters (fake,
// Claude Code, Codex) live in subpackages; domain types must not depend on them.
package host

import (
	"errors"
	"time"
)

// Enforcement describes what a host can actually guarantee, never what it
// merely reports. Advisory and unsupported controls must not be presented as
// enforced (BR05).
type Enforcement string

const (
	Enforced    Enforcement = "enforced"
	Advisory    Enforcement = "advisory"
	Unsupported Enforcement = "unsupported"
)

var (
	// ErrUnsupported is returned for a control the adapter does not implement.
	ErrUnsupported = errors.New("host: unsupported capability")
	// ErrInvalidSpec is returned for a launch/resume spec that cannot be honored.
	ErrInvalidSpec = errors.New("host: invalid spec")
	// ErrUnknownRun is returned when a handle does not belong to this adapter.
	ErrUnknownRun = errors.New("host: unknown run")
)

// Capabilities is the per-feature support matrix probed from a host.
type Capabilities struct {
	Host        string      `json:"host"`
	Version     string      `json:"version"`
	Launch      Enforcement `json:"launch"`
	Resume      Enforcement `json:"resume"`
	Stop        Enforcement `json:"stop"`
	EventStream Enforcement `json:"event_stream"`
}

// LaunchSpec is an immutable, already-resolved assignment. Argv is passed as a
// vector and is never interpolated into a shell string.
type LaunchSpec struct {
	AssignmentID string
	MissionID    string
	Workspace    string
	Argv         []string
	Deadline     time.Time
	Scenario     string
}

// ResumeSpec identifies an attempt to continue after an interruption.
type ResumeSpec struct {
	RunID    string
	Deadline time.Time
}

// RunHandle identifies one durable execution attempt.
type RunHandle struct {
	RunID           string `json:"run_id"`
	Attempt         int    `json:"attempt"`
	Host            string `json:"host"`
	NativeSessionID string `json:"native_session_id,omitempty"`
}

// Event is a normalized execution observation. Sequence is assigned by the
// producing adapter/controller, not inferred from wall clocks.
type Event struct {
	SchemaVersion string         `json:"schema_version"`
	EventID       string         `json:"event_id"`
	MissionID     string         `json:"mission_id"`
	RunID         string         `json:"run_id"`
	Attempt       int            `json:"attempt"`
	Sequence      int64          `json:"sequence"`
	Timestamp     time.Time      `json:"timestamp"`
	Source        string         `json:"source"`
	Type          string         `json:"type"`
	Payload       map[string]any `json:"payload,omitempty"`
}

// Host is the port every execution adapter implements. Start returns the
// handle before any process work is observed, so launch intent can be recorded
// first; the returned events are the deterministic observations of this call.
type Host interface {
	Probe() Capabilities
	Start(spec LaunchSpec) (RunHandle, []Event, error)
	Resume(spec ResumeSpec) (RunHandle, []Event, error)
	Stop(handle RunHandle) error
}
