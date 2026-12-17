// Package mission defines the domain types, the mission state machine and
// dependency-graph validation. It has no storage or transport dependency.
package mission

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// State is a mission lifecycle state (docs/03-System-Design.md).
type State string

// Lifecycle states. State and stop reason are separate.
const (
	Draft           State = "Draft"
	Ready           State = "Ready"
	Running         State = "Running"
	WaitingApproval State = "WaitingApproval"
	Verifying       State = "Verifying"
	Interrupted     State = "Interrupted"
	Blocked         State = "Blocked"
	Succeeded       State = "Succeeded"
	Failed          State = "Failed"
	Cancelled       State = "Cancelled"
)

var states = []State{
	Draft, Ready, Running, WaitingApproval, Verifying,
	Interrupted, Blocked, Succeeded, Failed, Cancelled,
}

// States returns the lifecycle states in documentation order.
func States() []State { return append([]State(nil), states...) }

// Valid reports whether s is a known state.
func (s State) Valid() bool {
	for _, known := range states {
		if s == known {
			return true
		}
	}
	return false
}

// ParseState validates a state name. Matching is exact: the contract uses
// canonical capitalisation, and accepting "ready" would hide a client bug.
func ParseState(v string) (State, error) {
	s := State(v)
	if !s.Valid() {
		return "", fmt.Errorf("unknown state %q (known: %s)", v, strings.Join(StateNames(), ", "))
	}
	return s, nil
}

// StateNames returns the state names as strings.
func StateNames() []string {
	out := make([]string, len(states))
	for i, s := range states {
		out[i] = string(s)
	}
	return out
}

// transitions is the accepted state machine. A transition not listed here is
// rejected; terminal states have no outgoing edge.
var transitions = map[State][]State{
	Draft:           {Ready},
	Ready:           {Running},
	Running:         {WaitingApproval, Verifying, Interrupted, Blocked, Failed, Cancelled},
	WaitingApproval: {Running, Cancelled},
	Verifying:       {Running, Succeeded, Interrupted, Failed},
	Interrupted:     {Ready, Cancelled},
	Blocked:         {Ready},
}

// CanTransition reports whether from→to is an accepted edge.
func CanTransition(from, to State) bool {
	for _, candidate := range transitions[from] {
		if candidate == to {
			return true
		}
	}
	return false
}

// AllowedFrom returns the outgoing states of from.
func AllowedFrom(from State) []State {
	return append([]State(nil), transitions[from]...)
}

// RequiresReason reports whether entering to requires a non-empty reason.
// Terminal failure, blockage and interruption must say why.
func RequiresReason(to State) bool {
	switch to {
	case Interrupted, Blocked, Failed, Cancelled:
		return true
	}
	return false
}

// Criterion is one acceptance criterion of a goal.
type Criterion struct {
	ID        string `json:"criterion_id"`
	Statement string `json:"statement"`
	Mandatory bool   `json:"mandatory"`
}

// Goal is the approved scope of a mission.
type Goal struct {
	Statement   string      `json:"statement"`
	Constraints []string    `json:"constraints,omitempty"`
	Criteria    []Criterion `json:"acceptance_criteria"`
}

// Mission is the versioned, governed unit of work.
type Mission struct {
	SchemaVersion string    `json:"schema_version"`
	ID            string    `json:"mission_id"`
	Revision      int64     `json:"revision"`
	State         State     `json:"state"`
	Reason        string    `json:"reason,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	Goal          Goal      `json:"goal"`
	// UpdatedAt is persisted but not part of the mission contract.
	UpdatedAt time.Time `json:"-"`
}

// Event is one append-only journal record.
type Event struct {
	SchemaVersion string         `json:"schema_version"`
	EventID       string         `json:"event_id"`
	MissionID     string         `json:"mission_id"`
	TaskID        string         `json:"task_id,omitempty"`
	RunID         string         `json:"run_id,omitempty"`
	Attempt       int            `json:"attempt,omitempty"`
	Sequence      int64          `json:"sequence"`
	Timestamp     time.Time      `json:"timestamp"`
	Source        string         `json:"source"`
	Type          string         `json:"type"`
	Payload       map[string]any `json:"payload,omitempty"`
}

var idPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// ErrInvalidMission reports a mission that violates the domain contract.
var ErrInvalidMission = errors.New("invalid mission")

// IDPattern returns the canonical identifier pattern shared with the mission
// schema; tests compare the schema against it.
func IDPattern() string { return idPattern.String() }

// ValidID reports whether id satisfies the mission/task identifier pattern.
func ValidID(id string) bool { return idPattern.MatchString(id) }

// ValidateGoal checks goal shape without requiring identifiers to be unique
// across missions.
func ValidateGoal(goal Goal) error {
	if strings.TrimSpace(goal.Statement) == "" {
		return errors.New("goal statement is required")
	}
	if len(goal.Criteria) == 0 {
		return errors.New("at least one acceptance criterion is required")
	}
	seen := make(map[string]bool, len(goal.Criteria))
	for i, c := range goal.Criteria {
		if !idPattern.MatchString(c.ID) {
			return fmt.Errorf("criterion %d: invalid criterion_id %q", i+1, c.ID)
		}
		if seen[c.ID] {
			return fmt.Errorf("duplicate criterion_id %q", c.ID)
		}
		seen[c.ID] = true
		if strings.TrimSpace(c.Statement) == "" {
			return fmt.Errorf("criterion %q: statement is required", c.ID)
		}
	}
	return nil
}

// New builds a Draft mission at revision 1.
func New(id string, goal Goal, now time.Time) (Mission, error) {
	if !ValidID(id) {
		return Mission{}, fmt.Errorf("%w: invalid mission_id %q", ErrInvalidMission, id)
	}
	if err := ValidateGoal(goal); err != nil {
		return Mission{}, err
	}
	at := now.UTC()
	return Mission{
		SchemaVersion: "1",
		ID:            id,
		Revision:      1,
		State:         Draft,
		CreatedAt:     at,
		UpdatedAt:     at,
		Goal:          goal,
	}, nil
}
