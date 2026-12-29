package store

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
)

// NativeBill records an operator-attributed final charge. Keep the original
// observation intact for checkpoint recovery and historical comparison.
type NativeBill struct {
	Amount  int64  `json:"charged_nusd"`
	Source  string `json:"source_digest"`
	Settled string `json:"settled_at"`
}
type NativeBudget struct {
	Mission   string        `json:"mission_id"`
	Turns     int           `json:"turns"`
	Limit     int64         `json:"limit_nusd"`
	Held      int64         `json:"held_nusd"`
	Reported  int64         `json:"reported_nusd"`
	Estimated int64         `json:"estimated_nusd"`
	Billed    int64         `json:"billed_nusd"`
	Remaining int64         `json:"remaining_nusd"`
	Entries   []NativeEntry `json:"entries,omitempty"`
}

type NativeEntry struct {
	RunID      string      `json:"run_id"`
	Host       string      `json:"host"`
	Model      string      `json:"model"`
	Assignment string      `json:"assignment"`
	Generation int         `json:"generation"`
	Outcome    string      `json:"outcome"`
	Reserve    int64       `json:"reserved_nusd"`
	Observed   *int64      `json:"observed_nusd,omitempty"`
	Basis      string      `json:"basis"`
	Effective  int64       `json:"effective_nusd"`
	Binding    string      `json:"binding,omitempty"`
	Bill       *NativeBill `json:"bill,omitempty"`
}

// Binding covers immutable attempt facts only. Replaying a final receipt
// must produce the same digest after settlement. Omit active attempts.
func (n NativeTurn) Binding(mission string) string {
	if n.Outcome == "" {
		return ""
	}
	raw, _ := json.Marshal([]any{"native-billing-v1", mission, n.RunID, n.Operation, n.Host, n.Model, n.Assignment, n.Generation, n.Outcome, n.Artifact, n.Limit, n.Reserve, n.Cost})
	return fmt.Sprintf("sha256:%x", sha256.Sum256(raw))
}

func ProjectNativeBudget(mission string, turns []NativeTurn, details bool) (NativeBudget, error) {
	b := NativeBudget{Mission: mission, Turns: len(turns)}
	var used int64
	for _, t := range turns {
		if t.Limit <= 0 || b.Limit != 0 && b.Limit != t.Limit {
			return NativeBudget{}, ErrBudget
		}
		b.Limit = t.Limit
		amount, basis, total := t.Reserve, "held", &b.Held
		if t.Bill != nil {
			amount, basis, total = t.Bill.Amount, "billed", &b.Billed
		} else if t.Cost != nil {
			if t.Host == "codex" {
				amount, basis, total = *t.Cost, "estimated", &b.Estimated
			} else {
				amount, basis, total = *t.Cost, "reported", &b.Reported
			}
		}
		if amount < 0 || amount > math.MaxInt64-used {
			return NativeBudget{}, ErrBudget
		}
		used += amount
		*total += amount
		if details {
			b.Entries = append(b.Entries, NativeEntry{RunID: t.RunID, Host: t.Host, Model: t.Model, Assignment: t.Assignment, Generation: t.Generation, Outcome: t.Outcome, Reserve: t.Reserve, Observed: t.Cost, Basis: basis, Effective: amount, Binding: t.Binding(mission), Bill: t.Bill})
		}
	}
	b.Remaining = b.Limit - used
	return b, nil
}

// CostProvider separates controller estimates, provider reports and
// operator-attributed invoice lines even when two hosts share a model ID.
func CostProvider(basis string) string {
	switch basis {
	case "estimated", "billed-codex":
		return "codex"
	case "reported", "billed-claude-code":
		return "claude-code"
	}
	return ""
}

func BilledBasis(basis string) bool { return basis == "billed-codex" || basis == "billed-claude-code" }
