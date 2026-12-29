// Package store defines the local state port. The SQLite implementation lives
// in internal/store/sqlite; mission logic does not depend on it.
package store

import (
	"context"
	"errors"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/policy"
)

// Lease identifies a single remote execution under an authenticated channel.
type Lease struct{ Session, Contract, Peer, Channel, Attempt string }

// Store is the controller's durable state port. A transition and its event
// are committed atomically, with an optimistic revision check.
type Store interface {
	ApplyRedirect(context.Context, RedirectPlan) (Redirect, error)
	QueueRedirect(ctx context.Context, missionID, runID, digest string) (Redirect, error)
	WithdrawRedirect(ctx context.Context, missionID string, id int64) error
	Redirects(ctx context.Context, missionID string) ([]Redirect, error)
	SettleDispatch(context.Context, Charge) error
	ScheduleRemote(context.Context, string, string, int64, int64, int, int64, int64) ([]Dispatch, error)
	Claim(context.Context, Lease, int64) error
	Renew(context.Context, Lease, int64) error
	ReportLease(context.Context, Lease, []byte) error
	ReviewLease(context.Context, string, string, []byte) error
	Receive(context.Context, string, string, []byte) (bool, error)
	Inbox(context.Context, string, string) ([]byte, error)
	PublishDispatch(context.Context, string, string, bool, []byte) error
	DispatchReport(context.Context, string) ([]byte, error)
	EconomicEvidence(context.Context, string, string, string, EconomicContext) ([]EconomicSample, error)
	CurrentRunMemory(context.Context, string) (map[string]bool, error)
	NativeTurns(context.Context, string) ([]NativeTurn, error)
	SettleNative(ctx context.Context, missionID, runID, binding, source string, amount int64) error
	DispatchTrace(context.Context, string) (DispatchTrace, error)
	DispatchHistory(context.Context, int) ([]Dispatch, error)
	Schedule(context.Context, string, string, int64) error
	ScheduleBudget(context.Context, string, string, int64, int64, int, int64, int64) ([]Dispatch, error)
	ScheduleSeries(context.Context, string, string, int64, int64, int) ([]Dispatch, error)
	CancelDispatch(context.Context, string) error
	Reserve(context.Context, string, string) error
	FinishDispatch(context.Context, string, string, bool) error
	Dispatch(context.Context, string) (Dispatch, error)
	PutNote(context.Context, Note, int64) (Note, error)
	ChangeNote(context.Context, string, string, int64, string, string) error
	SummarizeNative(context.Context, string, string, string) (SessionSummary, error)
	SummarizeSessions(context.Context, string, string, string) (SessionSummary, error)
	SearchSessions(context.Context, string, string, string) ([]SessionMatch, error)
	SearchNotes(context.Context, string, string) ([]Note, error)
	Verify(context.Context, string, int64) (mission.Event, error)
	Readiness(context.Context, string, int64, string) (map[string]any, error)
	Approve(context.Context, string, int64, string) (mission.Mission, mission.Event, error)
	CreateMission(ctx context.Context, m mission.Mission) (mission.Event, error)
	LoadMission(ctx context.Context, id string) (mission.Mission, error)
	Transition(ctx context.Context, id string, expectRevision int64, to mission.State, reason string, now time.Time) (mission.Mission, mission.Event, error)
	AddTask(ctx context.Context, missionID string, task mission.Task, deps []mission.Dependency, now time.Time) (mission.Event, error)
	Tasks(ctx context.Context, missionID string) ([]mission.Task, []mission.Dependency, error)
	Events(ctx context.Context, missionID string, afterSequence int64) ([]mission.Event, error)
	ValidateDAG(ctx context.Context, missionID string) ([]string, error)
	BeginLocalRun(ctx context.Context, missionID string, expectRevision int64, input HostWorkspace, argv []string, now time.Time) (mission.Mission, Attempt, mission.Event, error)
	BeginRun(ctx context.Context, missionID string, expectRevision int64, workspace string, argv []string, now time.Time) (mission.Mission, Attempt, mission.Event, error)
	BeginHostRun(ctx context.Context, missionID string, expectRevision int64, workspace HostWorkspace, argv []string, hostName string, now time.Time) (mission.Mission, Attempt, mission.Event, error)
	RecordProcess(ctx context.Context, missionID, runID string, pid int, pidStart string) error
	RecordNativeSession(ctx context.Context, missionID, runID, sessionID string) error
	AppendObservation(ctx context.Context, missionID string, observation Observation) (mission.Event, bool, error)
	FinishRun(ctx context.Context, missionID, runID string, result RunResult, now time.Time) (mission.Mission, Attempt, mission.Event, error)
	Attempts(ctx context.Context, missionID string) ([]Attempt, error)
	ListActiveAttempts(ctx context.Context) ([]Attempt, error)
	ReconcileAttempt(ctx context.Context, missionID string, attemptNumber int, now time.Time, check func(pid int, identity string) Liveness, force bool) (mission.Mission, Attempt, mission.Event, error)
	Close() error
}

// Store errors. Callers match them with errors.Is.
var (
	ErrVerification        = errors.New("current independent verification and explicit receipt approval required")
	ErrNotFound            = errors.New("mission not found")
	ErrMissionExists       = errors.New("mission already exists")
	ErrRedirect            = errors.New("pending or stale native redirect")
	ErrStaleRevision       = errors.New("stale revision")
	ErrInvalidTransition   = errors.New("transition not allowed")
	ErrReasonRequired      = errors.New("reason required")
	ErrMissionState        = errors.New("mission state does not allow this change")
	ErrTaskExists          = errors.New("task already exists")
	ErrInvalidRun          = errors.New("invalid run input")
	ErrAttemptNotFound     = errors.New("attempt not found")
	ErrAttemptNotActive    = errors.New("attempt is not active")
	ErrAttemptAlive        = errors.New("attempt process is still alive")
	ErrAttemptActive       = errors.New("attempt is still active")
	ErrAttemptUnverifiable = errors.New("attempt process liveness cannot be verified")
	ErrObservationConflict = errors.New("observation identity conflicts with recorded event")
	ErrIdentityConflict    = errors.New("attempt identity conflicts with recorded value")
)

// HostWorkspace identifies the controller-created input before an adapter
// starts. A missing baseline cannot authorize verification of native output.
type HostWorkspace struct {
	Native   *NativeReservation
	Context  *ContextManifest
	Request  *policy.Request
	Root     string
	Revision string
	Digest   string
}

// Note is an operator-authored recollection, never a controller instruction.
type Note struct {
	Scope          string `json:"scope"`
	ID             string `json:"id"`
	Revision       int64  `json:"revision"`
	Mission        string `json:"mission_id"`
	SourceRevision int64  `json:"source_revision"`
	Body           string `json:"body"`
	Digest         string `json:"digest"`
	Updated        string `json:"updated"`
	Stale          bool   `json:"stale"`
}

// DispatchTrace contains committed state transitions. Expiry is a clock
// observation, so State can be unknown while the last event remains leased.
type DispatchTrace struct {
	Session  string          `json:"session"`
	Contract string          `json:"contract_digest"`
	State    string          `json:"state"`
	Events   []DispatchEvent `json:"events"`
}
type DispatchEvent struct {
	Sequence int    `json:"sequence"`
	State    string `json:"state"`
	Updated  string `json:"updated"`
	Baseline bool   `json:"baseline,omitempty"`
}

// Dispatch is a durable single-use reservation, including uncertain outcomes.
type Dispatch struct {
	Charge     *Charge         `json:"charge,omitempty"`
	Remote     bool            `json:"remote,omitempty"`
	LeaseUntil int64           `json:"lease_until,omitempty"`
	Budget     *DispatchBudget `json:"budget,omitempty"`
	Due        int64           `json:"due_unix,omitempty"`
	Session    string          `json:"session"`
	Contract   string          `json:"contract_digest"`
	State      string          `json:"state"`
	Updated    string          `json:"updated"`
}

type ContextSource struct {
	Scope          string `json:"scope"`
	ID             string `json:"id"`
	Revision       int64  `json:"revision"`
	Mission        string `json:"mission_id"`
	SourceRevision int64  `json:"source_revision"`
	Digest         string `json:"digest"`
}

// ContextManifest records provenance only, excluding prompts and note bodies.
type ContextManifest struct {
	SkillDiscovery map[string]string `json:"skill_discovery,omitempty"`
	Inputs         map[string]string `json:"inputs,omitempty"`
	Model          string            `json:"model,omitempty"`
	Tokenizer      string            `json:"tokenizer,omitempty"`
	Tokens         int               `json:"tokens,omitempty"`
	TokenLimit     int               `json:"token_limit,omitempty"`
	Version        string            `json:"renderer_version"`
	Scope          string            `json:"scope"`
	Revision       int64             `json:"revision"`
	Format         string            `json:"format"`
	Digest         string            `json:"digest"`
	Canonical      string            `json:"canonical_digest"`
	Sources        []ContextSource   `json:"sources"`
}

// Charge is an operator-reconciled final billing line. No raw invoice is stored.
type Charge struct {
	Session  string `json:"session"`
	Contract string `json:"contract_digest"`
	Report   string `json:"report_digest"`
	Source   string `json:"source_digest"`
	Amount   int64  `json:"charged_nusd"`
}

// DispatchBudget counts held reservations and confirmed charges separately.
type DispatchBudget struct {
	Series    string `json:"series"`
	Ceiling   int64  `json:"budget_nusd"`
	Reserve   int64  `json:"reserve_nusd"`
	Held      int64  `json:"held_nusd"`
	Charged   int64  `json:"charged_nusd"`
	Remaining int64  `json:"remaining_nusd"`
}

// SessionMatch identifies a note version selected by a completed launch.
// The host session identifier and note contents stay inside the store.
type SessionMatch struct {
	Mission  string `json:"mission_id"`
	Run      string `json:"run_id"`
	Outcome  string `json:"outcome"`
	Ended    string `json:"ended_at"`
	Scope    string `json:"note_scope"`
	Note     string `json:"note_id"`
	Revision int64  `json:"note_revision"`
	Digest   string `json:"note_digest"`
}

// SessionSummary is recomputed from visible inputs. It must not be persisted
// as an independent note that outlives corrections or revocations.
type SessionSummary struct {
	Mission       string           `json:"mission_id"`
	Scope         string           `json:"scope"`
	MatchedPairs  int              `json:"matched_pairs"`
	Runs          int              `json:"runs"`
	Outcomes      map[string]int   `json:"outcomes"`
	LatestRun     string           `json:"latest_run,omitempty"`
	LatestOutcome string           `json:"latest_outcome,omitempty"`
	Excerpts      []SessionExcerpt `json:"untrusted_excerpts"`
}
type SessionExcerpt struct {
	SessionMatch
	Text      string `json:"text"`
	Truncated bool   `json:"truncated"`
}
