package store

import "errors"

var ErrBudget = errors.New("budget unavailable or exhausted")

// Amounts are integer billionths of a US dollar. A nil cost holds the
// reservation until an independently attributed charge is available.
type NativeReservation struct {
	RedirectID   int64
	PromptDigest string
	// GatePID and GateIdentity identify the controller that holds the only
	// release pipe. Both must be absent for adapters without an exec gate.
	GatePID                      int    `json:"-"`
	GateIdentity                 string `json:"-"`
	Operation, Assignment, Model string
	Generation                   int
	Session                      string `json:"-"`
	Limit, Reserve               int64
}
type NativeResult struct {
	Artifact string
	Cost     *int64
}
type NativeTurn struct {
	Bill *NativeBill
	NativeReservation
	NativeResult
	RunID, Host, Workspace, Outcome string
}

// EconomicContext selects comparable launches before the history size cap.
type EconomicContext struct {
	Reports bool
	Scope   string
	Resume  bool
	Summary bool
}

type EconomicSample struct {
	RunID, Format string
	Cost          int64
	Verified      bool
}

const SkillReportInput = "usage-report"
const SessionSummaryInput = "session-summary"

func (c EconomicContext) Mode() string {
	mode := "full"
	if c.Resume {
		mode = "resend"
	}
	if c.Summary {
		mode = "summary"
	}
	if c.Reports {
		mode += "+reports"
	}
	return mode
}

// Redirect binds an operator-reviewed prompt to one native successor.
// Admitted means reserved for launch, not confirmed provider execution.
type Redirect struct {
	ID          int64  `json:"id"`
	Mission     string `json:"mission_id"`
	Run         string `json:"run_id"`
	Digest      string `json:"prompt_digest"`
	State       string `json:"state"`
	Created     string `json:"created"`
	Resolved    string `json:"resolved,omitempty"`
	AdmittedRun string `json:"admitted_run,omitempty"`
}

// RedirectPlan binds a reviewed instruction to one slot in a mission's
// append-only redirect history. After is zero only for its first slot.
type RedirectPlan struct {
	Mission   string `json:"mission_id"`
	Run       string `json:"run_id"`
	Operation string `json:"operation"`
	Digest    string `json:"prompt_digest"`
	After     int64  `json:"after"`
}
