// Package host defines the execution-host boundary. Concrete adapters (fake,
// Claude Code, Codex) live in subpackages; domain types must not depend on them.
package host

import (
	"errors"
	"regexp"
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

// Normalized event types produced by host adapters. Unknown native records
// are preserved as EventHostOpaque; run.terminated is always the final event.
const (
	EventRunStarted    = "run.started"
	EventRunOutput     = "run.output"
	EventRunTerminated = "run.terminated"
	EventHostOpaque    = "host.event"
)

// Canonical run.terminated payload outcome values. Adapters may add fields
// (exit_code, signal, result, session_id, ...) but every terminal event must
// carry one of these outcomes.
const (
	OutcomeExited    = "exited"
	OutcomeFailed    = "failed"
	OutcomeSignaled  = "signaled"
	OutcomeTimedOut  = "timed_out"
	OutcomeCancelled = "cancelled"
	OutcomeUnknown   = "unknown"
)

// ValidOutcome reports whether o is a known terminal outcome.
func ValidOutcome(o string) bool {
	switch o {
	case OutcomeExited, OutcomeFailed, OutcomeSignaled, OutcomeTimedOut, OutcomeCancelled, OutcomeUnknown:
		return true
	}
	return false
}

var (
	// ErrUnsupported is returned for a control the adapter does not implement.
	ErrUnsupported = errors.New("host: unsupported capability")
	// ErrInvalidSpec is returned for a launch/resume spec that cannot be honored.
	ErrInvalidSpec = errors.New("host: invalid spec")
	// ErrIsolationUnavailable is returned when a native host cannot launch
	// inside a verified isolation boundary. Adapters must fail closed.
	ErrIsolationUnavailable = errors.New("host: isolation boundary unavailable")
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
	// Detail explains why a capability is unavailable (for example a failed
	// isolation boundary probe). It must not contain credentials or prompt
	// content.
	Detail string `json:"detail,omitempty"`
}

// LaunchSpec is an immutable, already-resolved assignment. Argv is passed as a
// vector and is never interpolated into a shell string. Native agent hosts use
// Prompt instead of Argv; a spec carrying both is invalid.
type LaunchSpec struct {
	// RegisterProcess is a synchronous controller callback for gated native
	// adapters. It must persist the identity without reentering the adapter.
	RegisterProcess func(int, string) error `json:"-"`
	// Model requests an explicit native model. MaxCostNUSD is an optional
	// provider-side ceiling. Unsupported native adapters must reject it.
	Model        string
	MaxCostNUSD  int64
	AssignmentID string
	MissionID    string
	Workspace    string
	Prompt       string
	Argv         []string
	Deadline     time.Time
	Scenario     string
	// RunID and Attempt are optional controller-assigned durable identity.
	// When RunID is empty the adapter allocates a host-local ID; when Attempt
	// is zero it defaults to 1. Supplied IDs must not collide with a known run.
	RunID   string
	Attempt int
}

// ResumeSpec identifies an attempt to continue an existing native session
// after an interruption. Adapters must never turn an incomplete or unknown
// resume request into a fresh launch: missing fields are invalid and unknown
// sessions fail. RunID and Attempt are controller-assigned durable identity,
// as in LaunchSpec.
type ResumeSpec struct {
	// RegisterProcess is a synchronous controller callback for gated native
	// adapters. It must persist the identity without reentering the adapter.
	RegisterProcess func(int, string) error `json:"-"`
	// Model requests an explicit native model. MaxCostNUSD is an optional
	// provider-side ceiling. Unsupported native adapters must reject it.
	Model           string
	MaxCostNUSD     int64
	RunID           string
	Attempt         int
	MissionID       string
	AssignmentID    string
	Workspace       string
	Prompt          string
	NativeSessionID string
	Deadline        time.Time
}

// RunHandle identifies one durable execution attempt. PID and
// ProcessIdentity are populated by local process adapters when available so
// the controller can persist them for crash reconciliation.
type RunHandle struct {
	RunID           string `json:"run_id"`
	Attempt         int    `json:"attempt"`
	Host            string `json:"host"`
	NativeSessionID string `json:"native_session_id,omitempty"`
	PID             int    `json:"pid,omitempty"`
	ProcessIdentity string `json:"process_identity,omitempty"`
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

// Host is the port every execution adapter implements. Start and Resume return
// a handle and an open event stream before the run terminates; the stream
// yields run.started first, zero or more observations and exactly one
// run.terminated, then closes. On error no run exists and no stream is
// returned. Stop cancels a known run and returns after it has terminated; it
// is idempotent once the run has ended.
type Host interface {
	Probe() Capabilities
	Start(spec LaunchSpec) (RunHandle, <-chan Event, error)
	Resume(spec ResumeSpec) (RunHandle, <-chan Event, error)
	Stop(handle RunHandle) error
}

var modelName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/+-]{0,127}$`)

func ValidModel(s string) bool { return modelName.MatchString(s) }
