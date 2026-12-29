package store

import "errors"

var ErrBudget = errors.New("native mission budget unavailable or exhausted")

// Amounts are integer billionths of a US dollar. A nil cost holds the
// reservation until an independently attributed charge is available.
type NativeReservation struct {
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
	NativeReservation
	NativeResult
	RunID, Host, Workspace, Outcome string
}

type EconomicSample struct {
	RunID, Format string
	Cost          int64
	Verified      bool
}
