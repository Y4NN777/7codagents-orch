package store

import (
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
	MissionID string     `json:"mission_id"`
	Attempt   int        `json:"attempt"`
	RunID     string     `json:"run_id"`
	Workspace string     `json:"workspace"`
	Argv      []string   `json:"argv"`
	PID       int        `json:"pid,omitempty"`
	PIDStart  string     `json:"pid_start,omitempty"`
	Outcome   RunOutcome `json:"outcome,omitempty"`
	ExitCode  int        `json:"exit_code"`
	Signal    int        `json:"signal,omitempty"`
	Reason    string     `json:"reason,omitempty"`
	StartedAt time.Time  `json:"started_at"`
	EndedAt   *time.Time `json:"ended_at,omitempty"`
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

// RunResult is the observed end of a supervised run, passed to FinishRun.
type RunResult struct {
	Outcome  RunOutcome
	ExitCode int
	Signal   int
	Reason   string
}
