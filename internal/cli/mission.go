package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/policy"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"github.com/Y4NN777/7codagents-orch/internal/store/sqlite"
)

// storeOpener opens the state database lazily, only after a command's
// arguments have been validated, so usage errors never create a database.
type storeOpener func() (store.Store, error)

func withStore(open storeOpener, fn func(store.Store) (any, error)) (any, error) {
	st, err := open()
	if err != nil {
		return nil, failf("store", err)
	}
	defer st.Close()
	return fn(st)
}

// missionCmd dispatches the mission subcommands. Each subcommand validates its
// flags and arguments before opening the state database.
func (a *App) missionCmd(args []string) (any, error) {
	if len(args) == 0 {
		return nil, usagef("mission requires a subcommand: create | show | transition | events | task | dag | run | redirect | attempts | reconcile | verify | readiness | approve | trace | graph | context")
	}
	open := storeOpener(a.openStore)
	switch args[0] {
	case "create":
		return missionCreate(open, args[1:])
	case "context":
		return a.missionContext(open, args[1:])
	case "improve":
		return missionImprove(open, args[1:])
	case "feedback":
		return missionFeedback(open, args[1:])
	case "graph":
		return missionGraph(open, args[1:])
	case "trace":
		return missionTrace(open, args[1:])
	case "show":
		return missionShow(open, args[1:])
	case "transition":
		return missionTransition(open, args[1:])
	case "events":
		return missionEvents(open, args[1:])
	case "task":
		return missionTask(open, args[1:])
	case "dag":
		return missionDAG(open, args[1:])
	case "redirect":
		return missionRedirect(open, args[1:])
	case "run":
		return a.missionRun(open, args[1:])
	case "settle":
		return missionSettle(open, args[1:])
	case "budget":
		return missionBudget(open, args[1:])
	case "attempts":
		return missionAttempts(open, args[1:])
	case "verify", "readiness", "approve":
		return missionReview(open, args[0], args[1:])
	case "reconcile":
		return missionReconcile(open, args[1:])
	default:
		return nil, usagef("unknown mission subcommand %q", args[0])
	}
}

func (a *App) openStore() (store.Store, error) {
	path := a.DBPath
	if path == "" {
		path = os.Getenv("ORCH_DB")
	}
	if path == "" {
		path = filepath.Join(".orch", "state.db")
	}
	return sqlite.Open(path)
}

func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

func parseFlags(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		return usagef("%s: %v", fs.Name(), err)
	}
	if fs.NArg() > 0 {
		return usagef("%s: unexpected argument %q", fs.Name(), fs.Arg(0))
	}
	return nil
}

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error {
	if strings.TrimSpace(v) == "" {
		return errors.New("empty value")
	}
	*s = append(*s, v)
	return nil
}

func missionCreate(open storeOpener, args []string) (any, error) {
	fs := newFlagSet("mission create")
	id := fs.String("id", "", "mission identifier")
	statement := fs.String("goal", "", "goal statement")
	var policyPath string
	fs.Func("policy", "immutable JSON policy profile", func(path string) error {
		if policyPath != "" || strings.TrimSpace(path) == "" {
			return errors.New("specify a single nonempty policy path")
		}
		policyPath = path
		return nil
	})
	var criteria, constraints stringList
	fs.Var(&criteria, "criterion", "acceptance criterion (ID:statement or statement), repeatable")
	fs.Var(&constraints, "constraint", "goal constraint, repeatable")
	if err := parseFlags(fs, args); err != nil {
		return nil, err
	}
	if *id == "" || *statement == "" {
		return nil, usagef("mission create requires --id and --goal")
	}
	if len(criteria) == 0 {
		return nil, usagef("mission create requires at least one --criterion")
	}
	bound, err := bindPolicy(policyPath, constraints)
	if err != nil {
		return nil, err
	}
	goal := mission.Goal{Statement: *statement, Constraints: bound}
	for i, raw := range criteria {
		c := mission.Criterion{Mandatory: true}
		if idx := strings.Index(raw, ":"); idx > 0 {
			c.ID = strings.TrimSpace(raw[:idx])
			c.Statement = strings.TrimSpace(raw[idx+1:])
		} else {
			c.ID = fmt.Sprintf("C-%d", i+1)
			c.Statement = strings.TrimSpace(raw)
		}
		goal.Criteria = append(goal.Criteria, c)
	}

	m, err := mission.New(*id, goal, time.Now())
	if err != nil {
		return nil, usagef("%v", err)
	}
	return withStore(open, func(st store.Store) (any, error) {
		event, err := st.CreateMission(context.Background(), m)
		if err != nil {
			return nil, storeError(err)
		}
		return map[string]any{"mission": m, "event": event}, nil
	})
}

func missionShow(open storeOpener, args []string) (any, error) {
	fs := newFlagSet("mission show")
	id := fs.String("id", "", "mission identifier")
	if err := parseFlags(fs, args); err != nil {
		return nil, err
	}
	if *id == "" {
		return nil, usagef("mission show requires --id")
	}
	return withStore(open, func(st store.Store) (any, error) {
		m, err := st.LoadMission(context.Background(), *id)
		if err != nil {
			return nil, storeError(err)
		}
		return m, nil
	})
}

func missionTransition(open storeOpener, args []string) (any, error) {
	fs := newFlagSet("mission transition")
	id := fs.String("id", "", "mission identifier")
	to := fs.String("to", "", "target state")
	reason := fs.String("reason", "", "reason (required for Interrupted, Blocked, Failed, Cancelled)")
	expect := fs.Int64("expect", -1, "expected revision; default is the revision read now")
	if err := parseFlags(fs, args); err != nil {
		return nil, err
	}
	if *id == "" || *to == "" {
		return nil, usagef("mission transition requires --id and --to")
	}
	target, err := mission.ParseState(*to)
	if err != nil {
		return nil, usagef("%v", err)
	}
	return withStore(open, func(st store.Store) (any, error) {
		ctx := context.Background()
		revision := *expect
		if revision < 0 {
			current, err := st.LoadMission(ctx, *id)
			if err != nil {
				return nil, storeError(err)
			}
			revision = current.Revision
		}
		m, event, err := st.Transition(ctx, *id, revision, target, *reason, time.Now())
		if err != nil {
			return nil, storeError(err)
		}
		return map[string]any{"mission": m, "event": event}, nil
	})
}

func missionEvents(open storeOpener, args []string) (any, error) {
	fs := newFlagSet("mission events")
	id := fs.String("id", "", "mission identifier")
	after := fs.Int64("after", 0, "only events with sequence greater than this")
	if err := parseFlags(fs, args); err != nil {
		return nil, err
	}
	if *id == "" {
		return nil, usagef("mission events requires --id")
	}
	return withStore(open, func(st store.Store) (any, error) {
		events, err := st.Events(context.Background(), *id, *after)
		if err != nil {
			return nil, storeError(err)
		}
		if events == nil {
			events = []mission.Event{}
		}
		return map[string]any{"mission_id": *id, "events": events}, nil
	})
}

func missionTask(open storeOpener, args []string) (any, error) {
	if len(args) == 0 || args[0] != "add" {
		return nil, usagef("mission task requires the subcommand: add")
	}
	fs := newFlagSet("mission task add")
	id := fs.String("id", "", "mission identifier")
	taskID := fs.String("task", "", "task identifier")
	contract := fs.String("contract", "", "contract digest")
	var needs stringList
	fs.Var(&needs, "needs", "prerequisite task (ID or ID=required-output), repeatable")
	if err := parseFlags(fs, args[1:]); err != nil {
		return nil, err
	}
	if *id == "" || *taskID == "" {
		return nil, usagef("mission task add requires --id and --task")
	}
	if !mission.ValidID(*taskID) {
		return nil, &codedError{code: ExitUsage, kind: "invalid_task",
			err: fmt.Errorf("%w: invalid task_id %q", mission.ErrInvalidTask, *taskID)}
	}
	deps := make([]mission.Dependency, 0, len(needs))
	for _, raw := range needs {
		dep := mission.Dependency{TaskID: *taskID, PrerequisiteID: raw}
		if idx := strings.Index(raw, "="); idx > 0 {
			dep.PrerequisiteID = strings.TrimSpace(raw[:idx])
			dep.RequiredOutput = strings.TrimSpace(raw[idx+1:])
		}
		deps = append(deps, dep)
	}
	return withStore(open, func(st store.Store) (any, error) {
		event, err := st.AddTask(context.Background(), *id, mission.Task{
			ID:             *taskID,
			State:          "Pending",
			ContractDigest: *contract,
		}, deps, time.Now())
		if err != nil {
			return nil, storeError(err)
		}
		return map[string]any{"mission_id": *id, "task_id": *taskID, "event": event}, nil
	})
}

func missionDAG(open storeOpener, args []string) (any, error) {
	fs := newFlagSet("mission dag")
	id := fs.String("id", "", "mission identifier")
	if err := parseFlags(fs, args); err != nil {
		return nil, err
	}
	if *id == "" {
		return nil, usagef("mission dag requires --id")
	}
	return withStore(open, func(st store.Store) (any, error) {
		order, err := st.ValidateDAG(context.Background(), *id)
		if err != nil {
			return nil, storeError(err)
		}
		if order == nil {
			order = []string{}
		}
		return map[string]any{"mission_id": *id, "valid": true, "order": order}, nil
	})
}

func missionAttempts(open storeOpener, args []string) (any, error) {
	fs := newFlagSet("mission attempts")
	id := fs.String("id", "", "mission identifier")
	active := fs.Bool("active", false, "list open attempts across all missions")
	if err := parseFlags(fs, args); err != nil {
		return nil, err
	}
	if *id == "" && !*active {
		return nil, usagef("mission attempts requires --id or --active")
	}
	if *id != "" && *active {
		return nil, usagef("mission attempts takes either --id or --active, not both")
	}
	return withStore(open, func(st store.Store) (any, error) {
		ctx := context.Background()
		if *active {
			attempts, err := st.ListActiveAttempts(ctx)
			if err != nil {
				return nil, storeError(err)
			}
			if attempts == nil {
				attempts = []store.Attempt{}
			}
			return map[string]any{"active": true, "attempts": attempts}, nil
		}
		attempts, err := st.Attempts(ctx, *id)
		if err != nil {
			return nil, storeError(err)
		}
		if attempts == nil {
			attempts = []store.Attempt{}
		}
		return map[string]any{"mission_id": *id, "attempts": attempts}, nil
	})
}

// storeError maps port errors to stable exit codes and machine kinds.
func storeError(err error) error {
	switch {
	case errors.Is(err, store.ErrRedirect):
		return &codedError{code: ExitBlocked, kind: "native_redirect", err: err}
	case errors.Is(err, store.ErrBudget):
		return &codedError{code: ExitBlocked, kind: "budget", err: err}
	case errors.Is(err, policy.ErrDenied):
		return &codedError{code: ExitBlocked, kind: "policy_denied", err: err}
	case errors.Is(err, store.ErrVerification):
		return &codedError{code: ExitBlocked, kind: "verification_required", err: err}
	case errors.Is(err, store.ErrStaleRevision):
		return &codedError{code: ExitInconsistent, kind: "stale_revision", err: err}
	case errors.Is(err, store.ErrReasonRequired):
		return &codedError{code: ExitUsage, kind: "reason_required", err: err}
	case errors.Is(err, store.ErrInvalidTransition):
		return &codedError{code: ExitFailed, kind: "invalid_transition", err: err}
	case errors.Is(err, store.ErrMissionState):
		return &codedError{code: ExitFailed, kind: "mission_state", err: err}
	case errors.Is(err, store.ErrMissionExists):
		return &codedError{code: ExitFailed, kind: "mission_exists", err: err}
	case errors.Is(err, store.ErrTaskExists):
		return &codedError{code: ExitFailed, kind: "task_exists", err: err}
	case errors.Is(err, store.ErrNotFound):
		return &codedError{code: ExitFailed, kind: "not_found", err: err}
	case errors.Is(err, store.ErrInvalidRun):
		return &codedError{code: ExitUsage, kind: "invalid_run", err: err}
	case errors.Is(err, store.ErrAttemptNotFound):
		return &codedError{code: ExitFailed, kind: "attempt_not_found", err: err}
	case errors.Is(err, store.ErrAttemptNotActive):
		return &codedError{code: ExitFailed, kind: "attempt_not_active", err: err}
	case errors.Is(err, store.ErrAttemptAlive):
		return &codedError{code: ExitBlocked, kind: "attempt_alive", err: err}
	case errors.Is(err, store.ErrAttemptActive):
		return &codedError{code: ExitBlocked, kind: "attempt_active", err: err}
	case errors.Is(err, store.ErrAttemptUnverifiable):
		return &codedError{code: ExitInconsistent, kind: "attempt_unverifiable", err: err}
	case errors.Is(err, mission.ErrInvalidMission):
		return &codedError{code: ExitUsage, kind: "invalid_mission", err: err}
	case errors.Is(err, mission.ErrInvalidTask), errors.Is(err, mission.ErrInvalidDependency):
		return &codedError{code: ExitUsage, kind: "invalid_task", err: err}
	case errors.Is(err, mission.ErrInvalidTaskState):
		return &codedError{code: ExitUsage, kind: "invalid_task_state", err: err}
	case errors.Is(err, mission.ErrCycle),
		errors.Is(err, mission.ErrMissingTask),
		errors.Is(err, mission.ErrSelfDependency),
		errors.Is(err, mission.ErrDuplicateDependency),
		errors.Is(err, mission.ErrDuplicateTask):
		return &codedError{code: ExitFailed, kind: "invalid_dag", err: err}
	default:
		return failf("store", err)
	}
}

func missionReview(open storeOpener, action string, args []string) (any, error) {
	fs := newFlagSet("mission " + action)
	id := fs.String("id", "", "mission identifier")
	rev := fs.Int64("expect", 0, "required mission revision")
	var receipt string
	if action != "verify" {
		fs.StringVar(&receipt, "receipt", "", "verification receipt identifier")
	}
	if err := parseFlags(fs, args); err != nil {
		return nil, err
	}
	if *id == "" || *rev < 1 {
		return nil, usagef("mission %s requires --id and --expect", action)
	}
	if action != "verify" && receipt == "" {
		return nil, usagef("mission %s requires --receipt", action)
	}
	return withStore(open, func(st store.Store) (any, error) {
		ctx := context.Background()
		if action == "readiness" {
			r, err := st.Readiness(ctx, *id, *rev, receipt)
			if err != nil {
				return nil, storeError(err)
			}
			return r, nil
		}
		if action == "approve" {
			m, ev, err := st.Approve(ctx, *id, *rev, receipt)
			if err != nil {
				return nil, storeError(err)
			}
			return map[string]any{"mission": m, "event": ev}, nil
		}
		ev, err := st.Verify(ctx, *id, *rev)
		if err != nil {
			return nil, storeError(err)
		}
		result := ev.Payload["receipt"].(map[string]any)
		if result["decision"] != "READY" {
			return result, storeError(store.ErrVerification)
		}
		return result, nil
	})
}
