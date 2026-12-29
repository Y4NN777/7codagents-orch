package cli

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/delivery"
	"github.com/Y4NN777/7codagents-orch/internal/execution"
	"github.com/Y4NN777/7codagents-orch/internal/policy"
	"github.com/Y4NN777/7codagents-orch/internal/provider"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"github.com/Y4NN777/7codagents-orch/internal/workflow"
)

// Every worker keeps its own durable intent and digest-only report. A
// retransmission reads the original report and never enters the executor.
func workRemote(ctx context.Context, st store.Store, id, contract, path, resend string, p policy.Profile, w workflow.Spec, adapter *provider.Adapter, authorized func() bool) (any, error) {
	grant, e := delivery.Load(path)
	if e != nil || grant.Mode != "worker" || grant.Contract != contract {
		return nil, deliveryError(delivery.ErrDenied)
	}
	binding, _ := json.Marshal([]string{"worker-v1", grant.Channel, grant.Peer, id, contract})
	local := delivery.Digest(binding)
	attempt := resend
	out := map[string]any{"session": id, "contract_digest": contract}
	if resend == "" {
		var nonce [16]byte
		if _, e = rand.Read(nonce[:]); e != nil {
			return nil, deliveryError(delivery.ErrUnknown)
		}
		attempt = hex.EncodeToString(nonce[:])
		out["attempt"] = attempt
		if _, e = preflight(p, w, adapter); e != nil {
			return workflowResult(workflow.Report{}, e)
		}
		if !authorized() {
			return nil, storeError(policy.ErrDenied)
		}
		if e = st.Reserve(ctx, attempt, local); e != nil {
			return nil, storeError(e)
		}
		until, err := grant.Work(ctx, path, "claim", id, attempt, nil)
		if err != nil {
			if err == delivery.ErrDenied {
				_ = st.FinishDispatch(ctx, attempt, local, false)
			}
			return out, deliveryError(err)
		}
		if err = runLeased(ctx, grant, path, st, id, attempt, local, until, p, w, adapter, authorized); err != nil {
			return out, err
		}
	}
	out["attempt"] = attempt
	d, e := st.Dispatch(ctx, attempt)
	if e != nil || d.Contract != local || !authorized() {
		return out, storeError(store.ErrStaleRevision)
	}
	raw, e := st.DispatchReport(ctx, attempt)
	if e != nil {
		return out, storeError(e)
	}
	var report workflow.Report
	if policy.DecodeContract(raw, &report) != nil || report.Passed != (d.State == "verified") {
		return out, storeError(store.ErrVerification)
	}
	if _, e = grant.Work(ctx, path, "report", id, attempt, &report); e != nil {
		return out, deliveryError(e)
	}
	out["report_digest"] = delivery.Digest(raw)
	out["state"] = "reported"
	out["passed"] = report.Passed
	return out, nil
}

func runLeased(ctx context.Context, c delivery.Config, path string, st store.Store, id, attempt, local string, until int64, p policy.Profile, w workflow.Spec, adapter *provider.Adapter, authorized func() bool) error {
	valid := func() bool { return authorized() && c.Current(path) }
	if until <= time.Now().Unix()+3 || !valid() {
		_ = st.CancelDispatch(ctx, attempt)
		return storeError(policy.ErrDenied)
	}
	live, stop := context.WithCancel(ctx)
	defer stop()
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		expiry := until
		for {
			select {
			case <-live.Done():
				return
			case <-ticker.C:
				if !authorized() {
					stop()
					return
				}
				renewal, cancel := context.WithDeadline(live, time.Unix(expiry, 0))
				next, e := c.Work(renewal, path, "renew", id, attempt, nil)
				cancel()
				if e != nil || next <= time.Now().Unix()+3 {
					stop()
					return
				}
				expiry = next
			}
		}
	}()
	joined := make(chan struct{})
	go func() { defer close(joined); supervise(live, stop, st, attempt, valid) }()
	report, e := workflow.RunWithProvider(live, p, w, adapter, func() error {
		if !valid() || live.Err() != nil {
			return policy.ErrDenied
		}
		return nil
	})
	interrupted := live.Err() != nil
	stop()
	<-joined
	<-done
	if errors.Is(e, execution.ErrContainerUnknown) {
		return deliveryError(delivery.ErrUnknown)
	}
	if interrupted || !valid() {
		_ = st.CancelDispatch(ctx, attempt)
		return deliveryError(delivery.ErrUnknown)
	}
	report.Passed = e == nil && report.Passed
	raw, err := json.Marshal(report)
	if err != nil {
		return storeError(store.ErrVerification)
	}
	if err = st.PublishDispatch(ctx, attempt, local, report.Passed, raw); err != nil {
		return storeError(err)
	}
	return nil
}

// Match an independently supplied final digest and the entire chain of
// declared steps. This does not run any remote tool a second time.
func matchesReview(w workflow.Spec, r workflow.Report, fingerprint, expected string) bool {
	return r.Passed && len(r.Steps) == len(w.Steps) && expected != "" && matchesSteps(w, r, fingerprint, expected)
}
func matchesFailure(w workflow.Spec, r workflow.Report, fingerprint string) bool {
	return !r.Passed && matchesSteps(w, r, fingerprint, "")
}
func matchesSteps(w workflow.Spec, r workflow.Report, fingerprint, expected string) bool {
	raw, e := json.Marshal(w)
	if e != nil || r.Digest != delivery.Digest(raw) || r.Steps == nil || len(r.Steps) > len(w.Steps) {
		return false
	}
	if !w.ConsistentOutputs(r.Steps) {
		return false
	}
	operations := make(map[string]bool)
	previous := delivery.Digest([]byte(w.Input))
	for i, item := range r.Steps {
		if item.Tool != w.Steps[i].Tool || item.Input != previous || item.Output == "" && (r.Passed || i != len(r.Steps)-1) {
			return false
		}
		action := policy.Invoke
		switch item.Tool {
		case provider.Upper, provider.Digest:
			if item.Tool == provider.Upper {
				action = policy.Delegate
			}
			if fingerprint == "" || item.Provider != fingerprint || item.Operation == "" || operations[item.Operation] {
				return false
			}
			operations[item.Operation] = true
		default:
			if item.Provider != "" || item.Operation != "" {
				return false
			}
		}
		if item.Action != action {
			return false
		}
		previous = item.Output
	}
	// A deadline may expire before the first step or between two steps.
	// A completed prefix can only support a negative review if work remains.
	if !r.Passed {
		return previous == "" || len(r.Steps) < len(w.Steps)
	}
	return previous == expected
}
