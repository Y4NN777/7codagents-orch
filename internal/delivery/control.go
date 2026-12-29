package delivery

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/policy"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

type request struct {
	Version  int    `json:"version"`
	Channel  string `json:"channel"`
	Contract string `json:"contract_digest"`
	Session  string `json:"session"`
	Action   string `json:"action"`
}

func (c Config) allows(q request) bool {
	if q.Version != 1 || q.Channel != c.Channel || q.Contract != c.Contract || !slices.Contains(c.Sessions, q.Session) || !time.Now().Before(c.Expires) {
		return false
	}
	return (q.Action == "status" || q.Action == "events") && (c.Mode == "observe" || c.Mode == "supervise") || q.Action == "cancel" && c.Mode == "supervise"
}

// Control never transmits an executable, profile or worker payload.
func (c Config) Control(ctx context.Context, path, action, id string) (store.Dispatch, error) {
	q := request{1, c.Channel, c.Contract, id, action}
	if action == "events" || !c.Current(path) || !c.allows(q) {
		return store.Dispatch{}, ErrDenied
	}
	b, _ := json.Marshal(q)
	raw, e := c.exchange(ctx, http.MethodPost, "/v1/control", b)
	if e != nil {
		return store.Dispatch{}, e
	}
	if !c.Current(path) {
		// The controller may have committed a cancellation before the
		// grant changed. Only a fresh authorized observation can tell.
		if action == "cancel" {
			return store.Dispatch{}, ErrUnknown
		}
		return store.Dispatch{}, ErrDenied
	}
	var d store.Dispatch
	if policy.DecodeContract([]byte(raw), &d) != nil || d.Contract != c.Contract || d.Session != id || d.State == "" || action == "cancel" && !stopping(d.State) {
		return store.Dispatch{}, ErrUnknown
	}
	return d, nil
}
func stopping(state string) bool { return state == "cancelled" || state == "stop_requested" }

func (c Config) handleControl(w http.ResponseWriter, r *http.Request, db store.Store, b []byte) {
	var q request
	if policy.DecodeContract(b, &q) != nil || !c.allows(q) {
		w.WriteHeader(403)
		return
	}
	if q.Action == "events" {
		trace, err := db.DispatchTrace(r.Context(), q.Session)
		if err != nil || trace.Contract != q.Contract {
			w.WriteHeader(403)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(trace)
		return
	}
	// Dispatch IDs are single-use and their contracts immutable. CancelDispatch
	// only transitions a pending or active row. Read back after concurrent calls.
	d, e := db.Dispatch(r.Context(), q.Session)
	if e != nil || d.Contract != q.Contract {
		w.WriteHeader(403)
		return
	}
	if q.Action == "cancel" && !stopping(d.State) {
		if d.State != "scheduled" && d.State != "reserved" && d.State != "leased" {
			w.WriteHeader(409)
			return
		}
		_ = db.CancelDispatch(r.Context(), q.Session)
		d, e = db.Dispatch(r.Context(), q.Session)
		if e != nil || d.Contract != q.Contract || !stopping(d.State) {
			w.WriteHeader(503)
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(d)
}

// Events returns the bounded lifecycle of one authorized dispatch. Check
// the grant again after I/O so a revoked observer cannot resume a stream.
func (c Config) Events(ctx context.Context, path, id string) (store.DispatchTrace, error) {
	q := request{1, c.Channel, c.Contract, id, "events"}
	if !c.Current(path) || !c.allows(q) {
		return store.DispatchTrace{}, ErrDenied
	}
	b, _ := json.Marshal(q)
	raw, err := c.exchange(ctx, http.MethodPost, "/v1/control", b)
	if err != nil {
		return store.DispatchTrace{}, err
	}
	if !c.Current(path) {
		return store.DispatchTrace{}, ErrDenied
	}
	var t store.DispatchTrace
	if policy.DecodeContract([]byte(raw), &t) != nil || t.Session != id || t.Contract != c.Contract || !validTrace(t) {
		return store.DispatchTrace{}, ErrUnknown
	}
	return t, nil
}

func validTrace(t store.DispatchTrace) bool {
	if len(t.Events) == 0 || len(t.Events) > 4 {
		return false
	}
	previous := ""
	for i, e := range t.Events {
		if e.Sequence != i+1 || (i > 0 && e.Baseline) {
			return false
		}
		if _, err := time.Parse(time.RFC3339Nano, e.Updated); err != nil {
			return false
		}
		valid := false
		switch e.State {
		case "scheduled":
			valid = i == 0
		case "reserved":
			valid = i == 0 || previous == "scheduled"
		case "leased", "cancelled":
			valid = previous == "scheduled"
		case "reported":
			valid = previous == "leased"
		case "stop_requested":
			valid = previous == "leased" || previous == "reserved"
		case "verified", "unverified":
			valid = previous == "reported" || previous == "reserved"
		default:
			return false
		}
		if !valid && !e.Baseline {
			return false
		}
		previous = e.State
	}
	return previous == t.State || previous == "leased" && t.State == "unknown"
}
