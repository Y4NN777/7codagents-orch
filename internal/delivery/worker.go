package delivery

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/policy"
	"github.com/Y4NN777/7codagents-orch/internal/provider"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"github.com/Y4NN777/7codagents-orch/internal/workflow"
)

type workRequest struct {
	request
	Attempt string           `json:"attempt"`
	Until   int64            `json:"until"`
	Report  *workflow.Report `json:"report,omitempty"`
}

var attemptID = regexp.MustCompile("^[0-9a-f]{32}$")
var hexDigest = regexp.MustCompile("^[0-9a-f]{64}$")

// Check the wire shape and digest chain. A valid receipt is still
// untrusted until the scheduling controller reviews it.
func validReport(r workflow.Report) bool {
	if !hash.MatchString(r.Digest) || r.Steps == nil || len(r.Steps) > 32 || r.Passed && len(r.Steps) == 0 {
		return false
	}
	for i, s := range r.Steps {
		if !hexDigest.MatchString(s.Decision) || !hash.MatchString(s.Input) || i > 0 && s.Input != r.Steps[i-1].Output {
			return false
		}
		if !hash.MatchString(s.Output) && (s.Output != "" || r.Passed || i != len(r.Steps)-1) {
			return false
		}
		action := policy.Invoke
		switch s.Tool {
		case provider.Upper, provider.Digest:
			if !hash.MatchString(s.Provider) || !hexDigest.MatchString(s.Operation) {
				return false
			}
			if s.Tool == provider.Upper {
				action = policy.Delegate
			}
		case "browser-dom", "replace", "contains", "excludes":
			if s.Provider != "" || s.Operation != "" {
				return false
			}
		default:
			return false
		}
		if s.Action != action {
			return false
		}
	}
	return true
}
func (c Config) permitsWork(q workRequest) bool {
	if c.Mode != "worker" || q.Version != 1 || q.Channel != c.Channel || q.Contract != c.Contract || !slices.Contains(c.Sessions, q.Session) || !attemptID.MatchString(q.Attempt) || !time.Now().Before(c.Expires) {
		return false
	}
	switch q.Action {
	case "claim", "renew":
		return q.Report == nil && q.Until > time.Now().Unix() && q.Until <= c.Expires.Unix() && q.Until <= time.Now().Unix()+30
	case "report":
		return q.Until == 0 && q.Report != nil && validReport(*q.Report)
	default:
		return false
	}
}

// Work sends only an agreed contract, a unique attempt and digest-only
// observations. A transport error never permits repeating a launch.
func (c Config) Work(ctx context.Context, path, action, id, attempt string, report *workflow.Report) (int64, error) {
	q := workRequest{request: request{1, c.Channel, c.Contract, id, action}, Attempt: attempt, Report: report}
	if action != "report" {
		q.Until = min(c.Expires.Unix(), time.Now().Unix()+20)
	}
	if !c.Current(path) || !c.permitsWork(q) {
		return 0, ErrDenied
	}
	b, e := json.Marshal(q)
	if e != nil || len(b) > 65536 {
		return 0, ErrDenied
	}
	ack, e := c.exchange(ctx, http.MethodPost, "/v1/work", b)
	if e != nil {
		return 0, e
	}
	if ack != Digest(b) || !c.Current(path) || q.Until != 0 && time.Now().Unix() >= q.Until {
		return 0, ErrUnknown
	}
	return q.Until, nil
}

func (c Config) handleWork(w http.ResponseWriter, r *http.Request, db store.Store, b []byte) {
	var q workRequest
	if policy.DecodeContract(b, &q) != nil || !c.permitsWork(q) {
		w.WriteHeader(403)
		return
	}
	l := store.Lease{Session: q.Session, Contract: q.Contract, Peer: c.Peer, Channel: q.Channel, Attempt: q.Attempt}
	var e error
	switch q.Action {
	case "claim":
		e = db.Claim(r.Context(), l, q.Until)
	case "renew":
		e = db.Renew(r.Context(), l, q.Until)
	case "report":
		raw, _ := json.Marshal(q.Report)
		e = db.ReportLease(r.Context(), l, raw)
	default:
		w.WriteHeader(403)
		return
	}
	if e != nil {
		w.WriteHeader(409)
		return
	}
	w.Write([]byte(Digest(b)))
}
