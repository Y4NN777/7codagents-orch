package delivery

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/Y4NN777/7codagents-orch/internal/policy"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

const redirectRoute = "/v1/native/redirect"

var operationID = regexp.MustCompile("^[0-9a-f]{32}$")
var runNumber = regexp.MustCompile("^[1-9][0-9]{0,18}$")

func RedirectContract(p store.RedirectPlan) string {
	b, _ := json.Marshal(p)
	return Digest(append([]byte("native-redirect/v1\n"), b...))
}

func (c Config) validRedirect() bool {
	p := c.Redirect
	if c.Mode != "redirect" || p == nil || len(c.Sessions) != 1 || p.Mission != c.Sessions[0] || p.After < 0 || !operationID.MatchString(p.Operation) {
		return false
	}
	n, ok := strings.CutPrefix(p.Run, p.Mission+"-run-")
	return ok && runNumber.MatchString(n) && hash.MatchString(strings.TrimPrefix(p.Digest, "context:")) && c.Contract == RedirectContract(*p)
}

// The peer can only request the exact decision installed by the receiver.
// The request carries no prompt, file path, provider session or launch data.
func (c Config) redirectRequest() request {
	return request{1, c.Channel, c.Contract, c.Redirect.Mission, "redirect"}
}

type redirectReceipt struct {
	Contract string         `json:"contract_digest"`
	Decision store.Redirect `json:"decision"`
}

func (c Config) SendRedirect(ctx context.Context, path string) (store.Redirect, error) {
	if !c.validRedirect() || !c.Current(path) {
		return store.Redirect{}, ErrDenied
	}
	b, _ := json.Marshal(c.redirectRequest())
	raw, err := c.exchange(ctx, http.MethodPost, redirectRoute, b)
	if err != nil {
		return store.Redirect{}, err
	}
	var receipt redirectReceipt
	if !c.Current(path) || policy.DecodeContract([]byte(raw), &receipt) != nil || receipt.Contract != c.Contract {
		return store.Redirect{}, ErrUnknown
	}
	r, p := receipt.Decision, c.Redirect
	if r.ID <= p.After || r.Mission != p.Mission || r.Run != p.Run || r.Digest != p.Digest || r.Created == "" {
		return store.Redirect{}, ErrUnknown
	}
	switch r.State {
	case "pending":
		if r.Resolved != "" || r.AdmittedRun != "" {
			return store.Redirect{}, ErrUnknown
		}
	case "admitted":
		if r.Resolved == "" || r.AdmittedRun == "" {
			return store.Redirect{}, ErrUnknown
		}
	case "withdrawn":
		if r.Resolved == "" || r.AdmittedRun != "" {
			return store.Redirect{}, ErrUnknown
		}
	default:
		return store.Redirect{}, ErrUnknown
	}
	return r, nil
}
func (c Config) handleRedirect(w http.ResponseWriter, r *http.Request, db store.Store, b []byte) {
	var q request
	if !c.validRedirect() || policy.DecodeContract(b, &q) != nil || q != c.redirectRequest() {
		w.WriteHeader(403)
		return
	}
	decision, err := db.ApplyRedirect(r.Context(), *c.Redirect)
	if errors.Is(err, store.ErrRedirect) {
		w.WriteHeader(409)
		return
	}
	if err != nil {
		w.WriteHeader(503)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(redirectReceipt{c.Contract, decision})
}
