package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Y4NN777/7codagents-orch/internal/continuity"
	"github.com/Y4NN777/7codagents-orch/internal/host"
	"github.com/Y4NN777/7codagents-orch/internal/host/codex"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"github.com/Y4NN777/7codagents-orch/internal/workspace"
)

type durableRun struct {
	provider                 string
	dir, from, model         string
	limit, reserve, redirect int64
	lease                    *continuity.Lease
}

func durableFlags(fs *flag.FlagSet) *durableRun {
	d := new(durableRun)
	fs.Func("redirect", "pending redirect ID for this resume", func(value string) error {
		id, err := strconv.ParseInt(value, 10, 64)
		if err != nil || id <= 0 || d.redirect != 0 {
			return errors.New("specify a single positive redirect ID")
		}
		d.redirect = id
		return nil
	})
	fs.StringVar(&d.dir, "checkpoint-dir", "", "private native controller directory")
	fs.StringVar(&d.from, "resume-from", "", "last completed run ID")
	fs.StringVar(&d.model, "native-model", "", "operator-pinned model identity")
	fs.Int64Var(&d.limit, "budget-nusd", 0, "mission budget in billionths of a dollar")
	fs.Int64Var(&d.reserve, "reserve-nusd", 0, "requested turn reservation")
	return d
}
func (d *durableRun) validate(name, src, digest string) error {
	if d.dir == "" && d.from == "" && d.model == "" && d.limit == 0 && d.reserve == 0 {
		return nil
	}
	if (name != "codex" && name != "claude" && name != "claude-code") || digest != "" || !host.ValidModel(d.model) || d.limit <= 0 || d.reserve <= 0 || d.reserve > d.limit || d.dir == "" || (d.from == "") != (src != "") {
		return usagef("durable native turns need a checkpoint directory, model, budget, reservation and exactly one of source or resume-from")
	}
	// The native boundary replaces /tmp before binding the workspace. The
	// controller key and state must remain on the hidden side of that mount.
	for _, p := range []string{d.dir, os.Getenv("ORCH_RESTART_KEY")} {
		for _, root := range []string{src, defaultCodexStateSource()} {
			if root == "" {
				continue
			}
			abs, e := filepath.Abs(root)
			if e != nil {
				return blockedTurn()
			}
			real, e := filepath.EvalSymlinks(abs)
			if e != nil {
				if root == src {
					return blockedTurn()
				}
				continue
			}
			rel, e := filepath.Rel(real, p)
			if e != nil || filepath.IsLocal(rel) {
				return blockedTurn()
			}
		}
		if filepath.Clean(p) != p || !strings.HasPrefix(p, "/tmp/") {
			return blockedTurn()
		}
	}
	return nil
}
func blockedTurn() error {
	return &codedError{code: ExitBlocked, kind: "native_continuity", err: continuity.ErrState}
}
func rollingAdapter() host.Host {
	return codex.New(codex.Options{StateSource: defaultCodexStateSource(), StateRoot: strings.TrimSpace(os.Getenv("ORCH_CODEX_STATE_ROOT")), IsolationPath: strings.TrimSpace(os.Getenv("ORCH_ISOLATION")), RollingResume: true})
}
func (d *durableRun) prepare(st store.Store, id, name, assignment string, input *store.HostWorkspace, adapter host.Host) error {
	d.provider = name
	turns, e := st.NativeTurns(context.Background(), id)
	if e != nil {
		return storeError(e)
	}
	if (d.from == "") != (len(turns) == 0) {
		return blockedTurn()
	}
	if len(turns) > 0 {
		last := turns[len(turns)-1]
		if last.RunID != d.from || last.Outcome != "exited" || last.Workspace != input.Root || last.Artifact != input.Digest || last.Model != d.model || last.Host != name || last.Assignment != assignment || last.Limit != d.limit {
			return blockedTurn()
		}
		events, e := st.Events(context.Background(), id, 0)
		if e != nil {
			return storeError(e)
		}
		for _, ev := range events {
			if ev.RunID == last.RunID && ev.Type == "run.started" {
				input.Revision, _ = ev.Payload["base_revision"].(string)
			}
		}
		if _, e = workspace.NativeFingerprint(input.Root, workspace.Artifact{Revision: input.Revision, Digest: last.Artifact}); e != nil {
			return blockedTurn()
		}
	}
	key := continuity.Key{Provider: name, Mission: id, Model: d.model, Assignment: assignment, Workspace: input.Root}
	l, e := continuity.Prepare(d.dir, key, len(turns), input.Digest)
	if e != nil {
		return blockedTurn()
	}
	d.lease = l
	if d.from != "" {
		if string(l.Previous.Context) != d.from || l.Previous.Session != turns[len(turns)-1].Session {
			return blockedTurn()
		}
		if name == "codex" {
			loader, ok := adapter.(interface{ LoadRollout([]byte) error })
			if !ok || loader.LoadRollout(l.Previous.Rollout) != nil {
				return blockedTurn()
			}
		}
	}
	input.Native = &store.NativeReservation{Operation: l.Operation(), Generation: len(turns), Session: l.Previous.Session, Assignment: assignment, Model: d.model, Limit: d.limit, Reserve: d.reserve}
	return nil
}
func (d *durableRun) launch(h host.Host, s host.LaunchSpec) (host.RunHandle, <-chan host.Event, error) {
	if d.lease != nil {
		s.Model = d.model
		if d.provider == "claude-code" {
			s.MaxCostNUSD = d.reserve
		}
		if e := d.lease.Reserve(); e != nil {
			return host.RunHandle{}, nil, e
		}
		if d.from != "" {
			return h.Resume(host.ResumeSpec{RegisterProcess: s.RegisterProcess, Model: s.Model, MaxCostNUSD: s.MaxCostNUSD, RunID: s.RunID, Attempt: s.Attempt, MissionID: s.MissionID, AssignmentID: s.AssignmentID, Workspace: s.Workspace, Prompt: s.Prompt, Deadline: s.Deadline, NativeSessionID: d.lease.Previous.Session})
		}
	}
	return h.Start(s)
}

func (d *durableRun) stage(st store.Store, h host.Host, s host.LaunchSpec, t *host.Event, r *store.RunResult) error {
	events, e := st.Events(context.Background(), s.MissionID, 0)
	if e != nil {
		return e
	}
	result := new(store.NativeResult)
	r.Native = result
	count := 0
	for _, ev := range events {
		if ev.RunID != s.RunID || ev.Type != "run.result" {
			continue
		}
		count++
		result.Cost = nativeCost(d.provider, d.model, ev.Payload)
	}
	if count != 1 {
		result.Cost = nil
		return errors.New("ambiguous native result")
	}
	if r.Outcome != store.RunExited {
		return nil
	}
	if t == nil || t.Payload["result"] != "success" || t.Payload["events_dropped"] != nil || t.Payload["spool_failed"] != nil {
		return continuity.ErrState
	}
	session, _ := t.Payload["session_id"].(string)
	if session == "" {
		return continuity.ErrState
	}
	result.Artifact, e = workspace.ArtifactDigest(s.Workspace)
	if e != nil {
		return e
	}
	snap := continuity.Snapshot{Session: session, Context: []byte(s.RunID), Artifact: result.Artifact}
	if x, ok := h.(interface{ TakeRollout() ([]byte, error) }); ok {
		snap.Rollout, e = x.TakeRollout()
		if e != nil {
			return fmt.Errorf("rollout unavailable: %w", e)
		}
		defer clear(snap.Rollout)
	}
	return d.lease.Stage(snap)
}

// The Codex rate is the same pinned estimate as the native session benchmark.
// A missing counter or unknown model leaves the reservation unresolved.
func nativeCost(provider, model string, p map[string]any) *int64 {
	if provider == "claude-code" {
		if usd, ok := p["total_cost_usd"].(float64); ok && usd >= 0 && usd < 1e9 {
			amount := int64(math.Ceil(usd * 1e9))
			return &amount
		}
		return nil
	}
	if provider != "codex" || model != "gpt-5.6-luna" {
		return nil
	}
	usage, _ := p["usage"].(map[string]any)
	read := func(key string) int64 {
		v, ok := usage[key].(float64)
		if !ok || v < 0 || v > 1e12 || math.Trunc(v) != v {
			return -1
		}
		return int64(v)
	}
	input, cached, output := read("input_tokens"), read("cached_input_tokens"), read("output_tokens")
	if input < cached || cached < 0 || output <= 0 {
		return nil
	}
	amount := (input-cached)*200 + cached*20 + output*1200
	return &amount
}

func missionBudget(open storeOpener, args []string) (any, error) {
	fs := newFlagSet("mission budget")
	details := fs.Bool("details", false, "show per-turn budget entries and billing bindings")
	id := fs.String("id", "", "mission identifier")
	if e := parseFlags(fs, args); e != nil {
		return nil, e
	}
	if *id == "" {
		return nil, usagef("mission budget requires --id")
	}
	return withStore(open, func(st store.Store) (any, error) {
		return nativeBudget(st, *id, *details)
	})
}

func nativeBudget(st store.Store, id string, details bool) (any, error) {
	ctx := context.Background()
	if _, e := st.LoadMission(ctx, id); e != nil {
		return nil, storeError(e)
	}
	rows, e := st.NativeTurns(ctx, id)
	if e != nil {
		return nil, storeError(e)
	}
	b, e := store.ProjectNativeBudget(id, rows, details)
	if e != nil {
		return nil, storeError(e)
	}
	return b, nil
}
