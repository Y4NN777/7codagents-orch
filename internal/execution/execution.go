// Package execution defines durable run observations and local supervision.
// Process-group controls do not provide worker isolation.
package execution

import (
	"errors"
	"time"
)

var (
	ErrUnsupported = errors.New("execution: mandatory isolation unsupported")
	ErrAdvisory    = errors.New("execution: advisory execution requires explicit consent")
	ErrUncertain   = errors.New("execution: process state uncertain")
	ErrBusy        = errors.New("execution: controller already owns this state")
)

type Identity struct {
	PID        int    `json:"pid"`
	Group      int    `json:"group"`
	BootID     string `json:"boot_id"`
	StartTicks string `json:"start_ticks"`
}

type Record struct {
	SchemaVersion         string    `json:"schema_version"`
	Revision              int64     `json:"revision"`
	ID                    string    `json:"run_id"`
	MissionID             string    `json:"mission_id"`
	AssignmentID          string    `json:"assignment_id"`
	Workspace             string    `json:"workspace"`
	StateDir              string    `json:"state_dir"`
	State                 string    `json:"state"`
	Reason                string    `json:"reason,omitempty"`
	Process               Identity  `json:"process"`
	Deadline              time.Time `json:"deadline"`
	Argv                  []string  `json:"argv"`
	ExitCode              *int      `json:"exit_code,omitempty"`
	CancellationRequested bool      `json:"cancellation_requested"`
	TerminationConfirmed  bool      `json:"termination_confirmed"`
	TerminationScope      string    `json:"termination_scope"`
	OutputTruncated       bool      `json:"output_truncated"`
}

type Spec struct {
	ID               string
	MissionID        string
	AssignmentID     string
	Workspace        string
	StateDir         string
	Argv             []string
	Deadline         time.Time
	Grace            time.Duration
	OutputLimit      int64
	AllowAdvisory    bool
	RequireIsolation bool
	CancelFile       string
}

// Observe must durably persist each observation before returning. In
// particular, launch intent must be committed before any process is created.
type Observe func(Record) error
