package cli

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/delivery"
	"github.com/Y4NN777/7codagents-orch/internal/execution"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/policy"
	"github.com/Y4NN777/7codagents-orch/internal/provider"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"github.com/Y4NN777/7codagents-orch/internal/workflow"
)

func contractFile(path string, max int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, failf("contract", err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, failf("contract", err)
	}
	if int64(len(data)) > max {
		return nil, usagef("contract too large")
	}
	return data, nil
}
func (a *App) workflowCommand(args []string) (any, error) {
	if len(args) > 0 && args[0] == "docker-cleanup" {
		fs := newFlagSet("workflow docker-cleanup")
		id := fs.String("container", "", "full Docker container ID")
		op := fs.String("operation", "", "reviewed provider operation ID")
		if err := parseFlags(fs, args[1:]); err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := execution.RemoveStopped(ctx, *id, *op); err != nil {
			if errors.Is(err, execution.ErrInvalidSpec) {
				return nil, usagef("provide a full --container ID and --operation")
			}
			return nil, &codedError{code: ExitBlocked, kind: "container_unconfirmed", err: err}
		}
		return map[string]any{"container": *id, "operation": *op, "removed": true}, nil
	}
	if len(args) > 0 && args[0] == "events" {
		return a.workflowEvents(args[1:])
	}
	if len(args) > 0 && args[0] == "settle" {
		return a.settleWorkflow(args[1:])
	}
	if len(args) > 0 && (args[0] == "inbox" || args[0] == "deliver" || args[0] == "receive") {
		return a.channelCommand(args)
	}
	if len(args) > 0 && args[0] == "history" {
		fs := newFlagSet("workflow history")
		limit := fs.Int("limit", 20, "maximum sessions")
		if err := parseFlags(fs, args[1:]); err != nil {
			return nil, err
		}
		if *limit < 1 || *limit > 100 {
			return nil, usagef("history limit must be between 1 and 100")
		}
		return withStore(a.openStore, func(st store.Store) (any, error) {
			entries, err := st.DispatchHistory(context.Background(), *limit)
			if err != nil {
				return nil, storeError(err)
			}
			return map[string]any{"sessions": entries}, nil
		})
	}
	if len(args) > 0 && (args[0] == "result" || args[0] == "status" || args[0] == "cancel") {
		fs := newFlagSet("workflow " + args[0])
		session := fs.String("session", "", "dispatch identifier")
		var remote string
		if args[0] != "result" {
			fs.Func("remote", "remote supervision grant", func(path string) error {
				if path == "" || remote != "" {
					return errors.New("specify one nonempty grant path")
				}
				remote = path
				return nil
			})
		}
		if err := parseFlags(fs, args[1:]); err != nil {
			return nil, err
		}
		if !mission.ValidID(*session) {
			return nil, usagef("workflow %s requires --session", args[0])
		}
		if remote != "" {
			grant, e := delivery.Load(remote)
			if e != nil {
				return nil, deliveryError(e)
			}
			d, e := grant.Control(context.Background(), remote, args[0], *session)
			if e != nil {
				return nil, deliveryError(e)
			}
			return d, nil
		}
		return withStore(a.openStore, func(st store.Store) (any, error) {
			if args[0] == "cancel" {
				if err := st.CancelDispatch(context.Background(), *session); err != nil {
					return nil, storeError(err)
				}
			}
			d, err := st.Dispatch(context.Background(), *session)
			if err != nil {
				return nil, storeError(err)
			}
			if args[0] == "result" {
				data, e := st.DispatchReport(context.Background(), *session)
				if e != nil {
					return nil, storeError(e)
				}
				var report workflow.Report
				if json.Unmarshal(data, &report) != nil || d.State != "reported" && report.Passed != (d.State == "verified") {
					return nil, storeError(store.ErrStaleRevision)
				}
				return map[string]any{"session": d.Session, "state": d.State, "contract_digest": d.Contract, "report_digest": delivery.Digest(data), "report": report}, nil
			}
			return d, nil
		})
	}
	if len(args) == 0 || (args[0] != "review" && args[0] != "work" && args[0] != "run" && args[0] != "schedule" && args[0] != "wait" && args[0] != "tick" && args[0] != "capabilities") {
		return nil, usagef("workflow requires capabilities, run, work, review, settle, schedule, wait, tick, cancel, history, events or status")
	}
	op := args[0]
	fs := newFlagSet("workflow " + op)
	var at, channel, resend string
	var remoteOnly bool
	var reviewedReport, expected string
	var failed bool
	if op == "review" {
		fs.BoolVar(&failed, "failed", false, "acknowledge a reported failure without approving success")
		fs.StringVar(&reviewedReport, "report-digest", "", "exact reported digest under review")
		fs.StringVar(&expected, "output-digest", "", "independently expected final output digest")
	}
	if op == "work" {
		fs.StringVar(&channel, "channel", "", "trusted worker grant")
		fs.StringVar(&resend, "resend", "", "retransmit a recorded attempt without running tools")
	}
	var every time.Duration
	var budget, reserve int64
	budgeted := false
	count := 1
	if op == "wait" || op == "tick" {
		fs.IntVar(&count, "count", 1, "number of scheduled occurrences")
	}
	if op == "schedule" {
		fs.BoolVar(&remoteOnly, "worker", false, "reserve exclusively for a remote worker")
		fs.Int64Var(&budget, "budget-nusd", 0, "total schedule allowance in billionths of a dollar")
		fs.Int64Var(&reserve, "reserve-nusd", 0, "per-occurrence reservation in billionths of a dollar")
		fs.DurationVar(&every, "every", 0, "interval between scheduled runs")
		fs.IntVar(&count, "count", 1, "number of scheduled occurrences")
		fs.StringVar(&at, "at", "", "RFC3339 due time")
	}
	session := fs.String("session", "", "single-use dispatch identifier")
	backend := fs.String("provider-backend", "local", "local or docker for v1 provider tools")
	script := fs.String("provider", "", "trusted v1 provider file")
	profile := fs.String("profile", "", "controller policy")
	spec := fs.String("spec", "", "workflow JSON")
	if err := parseFlags(fs, args[1:]); err != nil {
		return nil, err
	}
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "budget-nusd" || f.Name == "reserve-nusd" {
			budgeted = true
		}
	})
	if *backend != "local" && (*backend != "docker" || *script == "") {
		return nil, usagef("select local or docker with --provider")
	}
	if op == "work" && channel == "" {
		return nil, usagef("work requires --channel")
	}
	if remoteOnly && !budgeted {
		return nil, usagef("worker schedules require both budget flags")
	}
	if budgeted && (reserve <= 0 || reserve > budget) {
		return nil, usagef("schedule requires a positive --reserve-nusd within --budget-nusd")
	}
	if *profile == "" || (op != "capabilities" && *spec == "") || (op == "capabilities" && (*spec != "" || *session != "")) {
		return nil, usagef("provide --profile and a --spec for execution commands only")
	}
	raw, err := contractFile(*profile, 65536)
	if err != nil {
		return nil, err
	}
	reviewed := sha256.Sum256(raw)
	authorized := func() bool {
		current, readErr := contractFile(*profile, 65536)
		return readErr == nil && sha256.Sum256(current) == reviewed
	}
	p, err := policy.Parse(raw)
	if err != nil {
		return nil, usagef("invalid profile")
	}
	var adapter *provider.Adapter
	if *script != "" {
		data, readErr := contractFile(*script, 65536)
		build := provider.New
		if *backend == "docker" {
			build = provider.NewDocker
		}
		a, err := build(data)
		if readErr != nil || err != nil {
			return nil, &codedError{code: ExitUnsupported, kind: "provider", err: provider.ErrUnavailable}
		}
		adapter = &a
	}
	if op == "capabilities" {
		return capabilities(p, adapter), nil
	}
	raw, err = contractFile(*spec, 1<<20)
	if err != nil {
		return nil, err
	}
	var w workflow.Spec
	if policy.DecodeContract(raw, &w) != nil {
		return nil, usagef("invalid workflow")
	}
	if *session != "" || adapter != nil || op != "run" {
		if !mission.ValidID(*session) {
			return nil, usagef("a valid --session is required")
		}
		return withStore(a.openStore, func(st store.Store) (any, error) {
			ctx := context.Background()
			fingerprint := ""
			if adapter != nil {
				fingerprint = adapter.Fingerprint()
			}
			raw, err := json.Marshal([]any{p, w, fingerprint})
			if err != nil {
				return nil, err
			}
			contract := fmt.Sprintf("sha256:%x", sha256.Sum256(raw))
			switch op {
			case "review":
				if reviewedReport == "" || failed == (expected != "") {
					return nil, usagef("review requires --report-digest and either --output-digest or --failed")
				}
				if _, e := preflight(p, w, adapter); e != nil {
					return workflowResult(workflow.Report{}, e)
				}
				data, e := st.DispatchReport(ctx, *session)
				var report workflow.Report
				if e != nil || delivery.Digest(data) != reviewedReport || policy.DecodeContract(data, &report) != nil || failed && !matchesFailure(w, report, fingerprint) || !failed && !matchesReview(w, report, fingerprint, expected) || !authorized() {
					return nil, storeError(store.ErrVerification)
				}
				if e = st.ReviewLease(ctx, *session, contract, data); e != nil {
					return nil, storeError(e)
				}
				return st.Dispatch(ctx, *session)
			case "work":
				return workRemote(ctx, st, *session, contract, channel, resend, p, w, adapter, authorized)
			case "schedule":
				due, err := time.Parse(time.RFC3339, at)
				if err != nil || due.Nanosecond() != 0 || due.Unix() < 1 {
					return nil, usagef("schedule needs --at in RFC3339 whole seconds")
				}
				// Stop after complete preflight, before any tool call.
				report, err := preflight(p, w, adapter)
				if err != nil {
					return workflowResult(report, err)
				}
				if count != 1 || every != 0 {
					if count < 2 || count > 1000 || every < time.Second || every%time.Second != 0 || !mission.ValidID(fmt.Sprintf("%s.%d", *session, count)) {
						return nil, usagef("use --count 2..1000 and --every in whole seconds with a bounded session ID")
					}
				}
				if budgeted {
					schedule := st.ScheduleBudget
					if remoteOnly {
						schedule = st.ScheduleRemote
					}
					occurrences, e := schedule(ctx, *session, contract, due.Unix(), int64(every/time.Second), count, budget, reserve)
					if e != nil {
						return nil, storeError(e)
					}
					if count == 1 {
						return occurrences[0], nil
					}
					return map[string]any{"occurrences": occurrences}, nil
				}
				if count > 1 {
					occurrences, e := st.ScheduleSeries(ctx, *session, contract, due.Unix(), int64(every/time.Second), count)
					if e != nil {
						return nil, storeError(e)
					}
					return map[string]any{"occurrences": occurrences}, nil
				}
				if err := st.Schedule(ctx, *session, contract, due.Unix()); err != nil {
					return nil, storeError(err)
				}
				return st.Dispatch(ctx, *session)
			case "tick":
				return tickSchedule(ctx, st, *session, contract, count, p, w, adapter, authorized)
			case "wait":
				if count != 1 {
					return waitSeries(ctx, st, *session, contract, count, p, w, adapter, authorized)
				}
				if err := awaitDispatch(ctx, st, *session, contract, authorized); err != nil {
					return nil, storeError(err)
				}
			}
			return executeClaim(ctx, st, *session, contract, p, w, adapter, authorized)
		})
	}
	return workflowResult(workflow.Run(context.Background(), p, w))
}

func workflowResult(report workflow.Report, err error) (any, error) {
	switch {
	case errors.Is(err, policy.ErrDenied):
		return report, storeError(err)
	case errors.Is(err, provider.ErrUnavailable):
		return report, &codedError{code: ExitUnsupported, kind: "provider", err: err}
	case errors.Is(err, workflow.ErrBrowser):
		return report, &codedError{code: ExitUnsupported, kind: "browser", err: err}
	case err != nil:
		return report, failf("workflow", err)
	}
	return report, nil
}

// Waiters have no lease. The database arbitrates the actual dispatch after
// the deadline. A changed or missing profile invalidates the current waiter.
func awaitDispatch(ctx context.Context, st store.Store, id, contract string, authorized func() bool) error {
	for {
		if !authorized() {
			return policy.ErrDenied
		}
		d, err := st.Dispatch(ctx, id)
		if err != nil {
			return err
		}
		if d.Contract != contract || d.State != "scheduled" {
			return store.ErrStaleRevision
		}
		delay := time.Until(time.Unix(d.Due, 0))
		if delay <= 0 {
			return nil
		}
		if delay > time.Second {
			delay = time.Second
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
	}
}

// Stop work on lost authority or an unreadable reservation. A successful
// stop request alone never claims that all external effects have ceased.
func supervise(ctx context.Context, stop context.CancelFunc, st store.Store, id string, authorized func() bool) {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !authorized() {
				stop()
				_ = st.CancelDispatch(context.Background(), id)
				return
			}
			d, err := st.Dispatch(ctx, id)
			if err != nil || d.State != "reserved" {
				stop()
				return
			}
		}
	}
}

func preflight(p policy.Profile, w workflow.Spec, adapter *provider.Adapter) (workflow.Report, error) {
	ready := errors.New("preflight complete")
	r, err := workflow.RunWithProvider(context.Background(), p, w, adapter, func() error { return ready })
	if errors.Is(err, ready) {
		return r, nil
	}
	return r, err
}

// Reuse actual authorization without starting a browser or executing an adapter.
func capabilities(p policy.Profile, adapter *provider.Adapter) map[string]any {
	tools := map[string]string{}
	for _, tool := range []string{"replace", "contains", "excludes", "browser-dom", provider.Upper, provider.Digest} {
		step := workflow.Step{Tool: tool}
		if tool == "contains" || tool == "excludes" || tool == "replace" {
			step.Match = "probe"
		}
		_, err := preflight(p, workflow.Spec{Version: 1, ID: "probe", Steps: []workflow.Step{step}}, adapter)
		switch {
		case errors.Is(err, provider.ErrUnavailable):
			tools[tool] = "unconfigured"
		case errors.Is(err, policy.ErrDenied):
			tools[tool] = "denied"
		case err != nil:
			tools[tool] = "unavailable"
		case tool == "browser-dom" || tool == provider.Upper || tool == provider.Digest:
			tools[tool] = "allowed_unverified"
			paths := []string{"/usr/bin/bwrap"}
			if tool != "browser-dom" && adapter != nil && adapter.Docker() {
				paths = []string{"/usr/bin/docker"}
			}
			if tool == "browser-dom" {
				paths = append(paths, "/opt/google/chrome/chrome")
			}
			for _, path := range paths {
				info, err := os.Stat(path)
				if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
					tools[tool] = "unavailable"
				}
			}
		default:
			tools[tool] = "allowed"
		}
	}
	result := map[string]any{"backend": "local", "timeout_seconds": p.TimeoutSeconds, "tools": tools, "executed": false}
	if adapter != nil {
		result["provider_digest"] = adapter.Fingerprint()
		result["provider_backend"] = "local"
		if adapter.Docker() {
			result["provider_backend"] = "docker"
			result["provider_image"] = execution.DockerImage
		}
	}
	return result
}

func executeClaim(ctx context.Context, st store.Store, id, contract string, p policy.Profile, w workflow.Spec, adapter *provider.Adapter, authorized func() bool) (any, error) {
	reserved := false
	live, stop := context.WithCancel(ctx)
	defer stop()
	joined := make(chan struct{})
	report, err := workflow.RunWithProvider(live, p, w, adapter, func() error {
		if !authorized() {
			return policy.ErrDenied
		}
		if err := st.Reserve(ctx, id, contract); err != nil {
			return storeError(err)
		}
		reserved = true
		go func() {
			defer close(joined)
			supervise(live, stop, st, id, authorized)
		}()
		return nil
	})
	if reserved {
		stop()
		<-joined
		if errors.Is(err, execution.ErrContainerUnknown) {
			return report, &codedError{code: ExitBlocked, kind: "container_unconfirmed", err: err}
		}
		if !authorized() {
			_ = st.CancelDispatch(ctx, id)
			report.Passed = false
			return report, storeError(policy.ErrDenied)
		}
		report.Passed = err == nil && report.Passed
		data, mErr := json.Marshal(report)
		if mErr != nil {
			return nil, mErr
		}
		if saveErr := st.PublishDispatch(ctx, id, contract, report.Passed, data); saveErr != nil {
			report.Passed = false
			return report, storeError(saveErr)
		}
	}
	var coded *codedError
	if errors.As(err, &coded) {
		return report, err
	}
	return workflowResult(report, err)
}

func waitSeries(ctx context.Context, st store.Store, prefix, contract string, count int, p policy.Profile, w workflow.Spec, adapter *provider.Adapter, authorized func() bool) (any, error) {
	if count < 2 || count > 1000 || !mission.ValidID(fmt.Sprintf("%s.%d", prefix, count)) {
		return nil, usagef("wait requires a bounded series of 2 to 1000 occurrences")
	}
	series := make([]store.Dispatch, 0, count)
	for i := 1; i <= count; i++ {
		d, e := st.Dispatch(ctx, fmt.Sprintf("%s.%d", prefix, i))
		if e != nil {
			return nil, storeError(e)
		}
		if d.Contract != contract {
			return nil, storeError(store.ErrStaleRevision)
		}
		series = append(series, d)
	}
	for i, d := range series {
		if d.State == "verified" || d.State == "cancelled" {
			continue
		}
		if e := awaitDispatch(ctx, st, d.Session, contract, authorized); e != nil {
			return nil, storeError(e)
		}
		if result, e := executeClaim(ctx, st, d.Session, contract, p, w, adapter, authorized); e != nil {
			return result, e
		}
		finished, e := st.Dispatch(ctx, d.Session)
		if e != nil {
			return nil, storeError(e)
		}
		series[i] = finished
	}
	return map[string]any{"occurrences": series}, nil
}

// tickSchedule lets an external timer resume a reviewed schedule without
// holding a foreground process. Execute at most one occurrence per tick.
// The actual claim still races through the same atomic budget reservation.
func tickSchedule(ctx context.Context, st store.Store, prefix, contract string, count int, p policy.Profile, w workflow.Spec, adapter *provider.Adapter, authorized func() bool) (any, error) {
	if count < 1 || count > 1000 || count > 1 && !mission.ValidID(fmt.Sprintf("%s.%d", prefix, count)) {
		return nil, usagef("tick requires 1 to 1000 occurrences with bounded identifiers")
	}
	var pending []store.Dispatch
	for i := 1; i <= count; i++ {
		id := prefix
		if count > 1 {
			id = fmt.Sprintf("%s.%d", prefix, i)
		}
		d, e := st.Dispatch(ctx, id)
		if e != nil {
			return nil, storeError(e)
		}
		if d.Contract != contract || d.Due < 1 {
			return nil, storeError(store.ErrStaleRevision)
		}
		switch d.State {
		case "verified", "cancelled":
		case "scheduled":
			pending = append(pending, d)
		default:
			return nil, storeError(store.ErrStaleRevision)
		}
	}
	executed := ""
	if len(pending) > 0 && pending[0].Due <= time.Now().Unix() {
		id := pending[0].Session
		if result, e := executeClaim(ctx, st, id, contract, p, w, adapter, authorized); e != nil {
			return result, e
		}
		executed = id
		pending = pending[1:]
	}
	next := store.Dispatch{}
	if len(pending) > 0 {
		next = pending[0]
	}
	return map[string]any{"executed": executed, "next": next.Session, "next_due_unix": next.Due}, nil
}
