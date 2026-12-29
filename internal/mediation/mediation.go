// Package mediation governs worker-facing provider calls. A grant is an
// operator-controlled contract, never a field of the worker's tool request.
package mediation

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/policy"
	"github.com/Y4NN777/7codagents-orch/internal/provider"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"github.com/Y4NN777/7codagents-orch/internal/workflow"
)

type Grant struct {
	Version    int       `json:"version"`
	ID         string    `json:"id"`
	Mission    string    `json:"mission"`
	Revision   int64     `json:"revision"`
	Host       string    `json:"host"`
	Assignment string    `json:"assignment"`
	Run        string    `json:"run,omitempty"`
	Provider   string    `json:"provider_digest"`
	Expires    time.Time `json:"expires"`
	Budget     int64     `json:"budget_nusd"`
	Reserve    int64     `json:"reserve_nusd"`
	Calls      []Call    `json:"calls"`
}
type Call struct {
	Tool  string `json:"tool"`
	Input string `json:"input_digest"`
}
type Output struct {
	Value     string `json:"value"`
	Operation string `json:"operation"`
	Digest    string `json:"output_digest"`
}

// Adapter is a controller-selected provider. A native capture additionally
// requires a session matching the current grant at every policy decision.
type Adapter interface {
	Fingerprint() string
	Call(context.Context, string, string, string, string) (string, error)
}

type Service struct {
	db       store.Store
	grant    Grant
	adapter  Adapter
	current  func() bool
	contract string
	profile  policy.Profile
}

var ErrDenied = errors.New("operation unavailable or outside the current grant")
var hash = regexp.MustCompile("^sha256:[a-f0-9]{64}$")

func digest(s string) string { return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(s))) }

func (s *Service) valid(ctx context.Context) bool {
	g := s.grant
	if !s.current() || !time.Now().Before(g.Expires) {
		return false
	}
	m, e := s.db.LoadMission(ctx, g.Mission)
	if e != nil || m.Revision != g.Revision {
		return false
	}
	if g.Run == "" {
		return m.State == mission.Ready
	}
	if m.State != mission.Running {
		return false
	}
	turns, e := s.db.NativeTurns(ctx, g.Mission)
	if e != nil || len(turns) == 0 {
		return false
	}
	t := turns[len(turns)-1]
	return t.Session != "" && t.RunID == g.Run && t.Assignment == g.Assignment && t.Host == g.Host && t.Outcome == ""
}

func Open(ctx context.Context, db store.Store, g Grant, a Adapter, current func() bool) (*Service, error) {
	if a == nil || current == nil || g.Version != 1 || !mission.ValidID(g.ID) || !mission.ValidID(g.Mission) || !mission.ValidID(g.Assignment) || g.Host != "codex" && g.Host != "claude-code" || g.Provider != a.Fingerprint() || g.Reserve <= 0 || g.Budget < g.Reserve || len(g.Calls) < 1 || len(g.Calls) > 32 {
		return nil, ErrDenied
	}
	g.Calls = slices.Clone(g.Calls)
	b, e := json.Marshal(g)
	if e != nil {
		return nil, ErrDenied
	}
	s := &Service{db: db, grant: g, adapter: a, current: current, contract: digest("mediated-v1:" + string(b))}
	if !s.valid(ctx) {
		return nil, ErrDenied
	}
	m, e := db.LoadMission(ctx, g.Mission)
	if e != nil {
		return nil, ErrDenied
	}
	p, e := policy.Load(m.Goal.Constraints)
	if e != nil || p == nil {
		return nil, ErrDenied
	}
	s.profile = *p
	seen := map[Call]bool{}
	for i, c := range g.Calls {
		if !hash.MatchString(c.Input) || seen[c] || s.decide(i).Effect != policy.Allow {
			return nil, ErrDenied
		}
		seen[c] = true
	}
	// All due dates precede the current epoch. This is a finite set of
	// independently claimable slots, not a timer or an automatic retry.
	interval := int64(1)
	if len(g.Calls) == 1 {
		interval = 0
	}
	if _, e = db.ScheduleBudget(ctx, g.ID, s.contract, 1, interval, len(g.Calls), g.Budget, g.Reserve); e != nil {
		if !errors.Is(e, store.ErrStaleRevision) {
			return nil, e
		}
		for i := range g.Calls {
			d, err := db.Dispatch(ctx, s.id(i))
			if err != nil || d.Contract != s.contract || d.Budget == nil || d.Budget.Series != g.ID {
				return nil, ErrDenied
			}
		}
	}
	return s, nil
}
func (s *Service) id(i int) string {
	if len(s.grant.Calls) == 1 {
		return s.grant.ID
	}
	return fmt.Sprintf("%s.%d", s.grant.ID, i+1)
}
func (s *Service) decide(i int) policy.Decision {
	g, p := s.grant, s.profile
	c := g.Calls[i]
	action := policy.Invoke
	switch c.Tool {
	case provider.Upper:
		action = policy.Delegate
	case "browser.capture", "agent.delegate":
		if c.Tool == "agent.delegate" {
			action = policy.Delegate
		}
		bound, ok := s.adapter.(interface{ Bound(Grant) bool })
		if !ok || !bound.Bound(s.grant) {
			return policy.Decision{Effect: policy.Deny}
		}
	case provider.Digest:
	default:
		return policy.Decision{Effect: policy.Deny}
	}
	return p.Decide(policy.Request{Actor: policy.Controller, Action: action, Resource: c.Tool + "@" + g.Provider, Mission: g.Mission, Revision: g.Revision, Workspace: filepath.Join(p.WorkspaceRoot, s.id(i)), Input: c.Input, Subject: s.contract, Attempt: 1, Timeout: time.Duration(p.TimeoutSeconds) * time.Second, Isolated: true})
}

func (s *Service) Tools(ctx context.Context) []string {
	var tools []string
	if !s.valid(ctx) {
		return nil
	}
	for i, c := range s.grant.Calls {
		d, e := s.db.Dispatch(ctx, s.id(i))
		if e == nil && d.Contract == s.contract && d.State == "scheduled" && d.Budget != nil && d.Budget.Remaining >= d.Budget.Reserve && s.decide(i).Effect == policy.Allow && !slices.Contains(tools, c.Tool) {
			tools = append(tools, c.Tool)
		}
	}
	return tools
}

func (s *Service) Invoke(ctx context.Context, tool, input string) (Output, error) {
	if len(input) > 65536 || !s.valid(ctx) {
		return Output{}, ErrDenied
	}
	c := Call{tool, digest(input)}
	i := slices.Index(s.grant.Calls, c)
	if i < 0 {
		return Output{}, ErrDenied
	}
	decision := s.decide(i)
	id := s.id(i)
	if decision.Effect != policy.Allow || s.db.Reserve(ctx, id, s.contract) != nil {
		return Output{}, ErrDenied
	}
	deadline := time.Now().Add(time.Duration(s.profile.TimeoutSeconds) * time.Second)
	if s.grant.Expires.Before(deadline) {
		deadline = s.grant.Expires
	}
	live, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	if !s.valid(live) {
		return Output{}, ErrDenied
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-live.Done():
				return
			case <-ticker.C:
				d, e := s.db.Dispatch(live, id)
				if e != nil || d.State != "reserved" || !s.valid(live) {
					cancel()
					return
				}
			}
		}
	}()
	value, e := s.adapter.Call(live, s.profile.WorkspaceRoot, id, tool, input)
	interrupted := live.Err() != nil
	cancel()
	<-done
	if interrupted || !s.valid(ctx) {
		return Output{}, ErrDenied
	}
	step := workflow.Result{Action: policy.Invoke, Provider: s.grant.Provider, Operation: id, Tool: tool, Decision: decision.Digest, Input: c.Input}
	if tool == provider.Upper || tool == "agent.delegate" {
		step.Action = policy.Delegate
	}
	if e == nil {
		step.Output = digest(value)
	}
	report, _ := json.Marshal(workflow.Report{Digest: s.contract, Steps: []workflow.Result{step}, Passed: e == nil})
	if s.db.PublishDispatch(ctx, id, s.contract, e == nil, report) != nil || e != nil {
		return Output{}, ErrDenied
	}
	return Output{Value: value, Operation: id, Digest: step.Output}, nil
}
