package store

import (
	"fmt"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
)

// RunOutcome classifies how a supervised run ended. It is the store's own
// vocabulary: the store does not depend on the execution package.
type RunOutcome string

// Run outcomes. RunLost is only produced by reconciliation.
const (
	RunExited    RunOutcome = "exited"
	RunFailed    RunOutcome = "failed"
	RunTimedOut  RunOutcome = "timed_out"
	RunCancelled RunOutcome = "cancelled"
	RunSignaled  RunOutcome = "signaled"
	RunLost      RunOutcome = "lost"
)

// Valid reports whether o is a known outcome.
func (o RunOutcome) Valid() bool {
	switch o {
	case RunExited, RunFailed, RunTimedOut, RunCancelled, RunSignaled, RunLost:
		return true
	}
	return false
}

// MissionStateFor returns the mission state a run outcome moves to.
func MissionStateFor(o RunOutcome) (mission.State, bool) {
	switch o {
	case RunExited:
		return mission.Verifying, true
	case RunFailed, RunTimedOut, RunSignaled:
		return mission.Failed, true
	case RunCancelled:
		return mission.Cancelled, true
	case RunLost:
		return mission.Interrupted, true
	}
	return "", false
}

// Attempt is one supervised run of a mission. An attempt without EndedAt is
// active.
type Attempt struct {
	MissionID       string     `json:"mission_id"`
	Attempt         int        `json:"attempt"`
	RunID           string     `json:"run_id"`
	Workspace       string     `json:"workspace"`
	Host            string     `json:"host,omitempty"`
	NativeSessionID string     `json:"native_session_id,omitempty"`
	Argv            []string   `json:"argv"`
	PID             int        `json:"pid,omitempty"`
	PIDStart        string     `json:"pid_start,omitempty"`
	Outcome         RunOutcome `json:"outcome,omitempty"`
	ExitCode        int        `json:"exit_code"`
	Signal          int        `json:"signal,omitempty"`
	Reason          string     `json:"reason,omitempty"`
	StartedAt       time.Time  `json:"started_at"`
	EndedAt         *time.Time `json:"ended_at,omitempty"`
}

// Active reports whether the attempt has no recorded end yet.
func (a Attempt) Active() bool { return a.EndedAt == nil }

// Liveness is the store's tri-state view of a recorded process identity.
type Liveness string

// Liveness values. Only LivenessDead may be reconciled without an operator
// override; LivenessAlive is never reconciled.
const (
	LivenessAlive   Liveness = "alive"
	LivenessDead    Liveness = "dead"
	LivenessUnknown Liveness = "unknown"
)

// Observation is one host-emitted observation to append idempotently. The
// host event identity is (RunID, Attempt, HostEventID); replaying the same
// observation returns the existing journal event and appended=false. The
// controller owns run.started/run.terminated/run.reconciled and allocates
// mission journal event IDs and sequences.
type Observation struct {
	HostEventID  string
	HostSequence int64
	RunID        string
	Attempt      int
	Timestamp    time.Time
	Source       string
	Type         string
	Payload      map[string]any
}

// RunResult is the observed end of a supervised run, passed to FinishRun.
// Extra carries optional already-sanitized adapter terminal fields (for
// example result, session_id, events_dropped) merged into the run.terminated
// payload. Reserved keys (outcome, exit_code, signal, reason, host) always
// come from the store's canonical values and cannot be overridden.
type RunResult struct {
	Native   *NativeResult
	Outcome  RunOutcome
	ExitCode int
	Signal   int
	Reason   string
	Extra    map[string]any
}

// Validate checks that a result can finish a run and that its outcome, exit
// code and signal agree. RunLost is reserved for ReconcileAttempt.
func (r RunResult) Validate() error {
	if !r.Outcome.Valid() || r.Outcome == RunLost {
		return fmt.Errorf("%w: outcome %q cannot finish a run", ErrInvalidRun, r.Outcome)
	}
	if r.ExitCode < -1 || r.ExitCode > 255 {
		return fmt.Errorf("%w: exit code %d out of range", ErrInvalidRun, r.ExitCode)
	}
	if r.Signal < 0 || r.Signal > 64 {
		return fmt.Errorf("%w: signal %d out of range", ErrInvalidRun, r.Signal)
	}
	if r.Signal > 0 && r.ExitCode != -1 {
		return fmt.Errorf("%w: signaled result must use exit code -1", ErrInvalidRun)
	}
	switch r.Outcome {
	case RunExited:
		if r.ExitCode != 0 || r.Signal != 0 {
			return fmt.Errorf("%w: exited result requires code 0 and no signal", ErrInvalidRun)
		}
	case RunFailed:
		if r.Signal != 0 || r.ExitCode == 0 {
			return fmt.Errorf("%w: failed result requires a non-zero code and no signal", ErrInvalidRun)
		}
	case RunSignaled:
		if r.Signal == 0 {
			return fmt.Errorf("%w: signaled result requires a signal", ErrInvalidRun)
		}
	case RunTimedOut, RunCancelled:
		if r.Signal == 0 && r.ExitCode < 0 {
			return fmt.Errorf("%w: %s result requires a signal or an exit code", ErrInvalidRun, r.Outcome)
		}
	}
	return nil
}
