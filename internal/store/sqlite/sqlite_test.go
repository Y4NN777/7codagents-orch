package sqlite

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

var at = time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)

func openTemp(t *testing.T) (*DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "state.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db, path
}

func newMission(t *testing.T, id string) mission.Mission {
	t.Helper()
	m, err := mission.New(id, mission.Goal{
		Statement:   "fixture greeting",
		Constraints: []string{"no network"},
		Criteria:    []mission.Criterion{{ID: "C-1", Statement: "acceptance passes", Mandatory: true}},
	}, at)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func create(t *testing.T, db *DB, id string) mission.Mission {
	t.Helper()
	m := newMission(t, id)
	if _, err := db.CreateMission(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestCreateAndLoadRoundTrip(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	created := create(t, db, "M-001")

	loaded, err := db.LoadMission(ctx, "M-001")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.State != mission.Draft || loaded.Revision != 1 || loaded.SchemaVersion != "1" {
		t.Fatalf("loaded = %+v", loaded)
	}
	if loaded.Goal.Statement != created.Goal.Statement || len(loaded.Goal.Criteria) != 1 {
		t.Fatalf("goal not preserved: %+v", loaded.Goal)
	}
	if !loaded.CreatedAt.Equal(at) {
		t.Fatalf("created_at = %v", loaded.CreatedAt)
	}
	events, err := db.Events(ctx, "M-001", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Type != "mission.created" || events[0].Sequence != 1 {
		t.Fatalf("events = %+v", events)
	}
}

func TestDuplicateMission(t *testing.T) {
	db, _ := openTemp(t)
	create(t, db, "M-001")
	if _, err := db.CreateMission(context.Background(), newMission(t, "M-001")); !errors.Is(err, store.ErrMissionExists) {
		t.Fatalf("error = %v", err)
	}
}

func TestTransitionAndJournal(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	create(t, db, "M-001")

	steps := []struct {
		to     mission.State
		reason string
	}{
		{mission.Ready, ""},
		{mission.Running, ""},
		{mission.Interrupted, "worker crashed"},
		{mission.Ready, "reconciled"},
		{mission.Running, ""},
		{mission.Verifying, ""},
		{mission.Failed, "check failed"},
	}
	for i, step := range steps {
		wantRevision := int64(i + 2)
		m, ev, err := db.Transition(ctx, "M-001", wantRevision-1, step.to, step.reason, at.Add(time.Duration(i)*time.Minute))
		if err != nil {
			t.Fatalf("step %d (%s): %v", i, step.to, err)
		}
		if m.State != step.to || m.Revision != wantRevision {
			t.Fatalf("step %d mission = %+v", i, m)
		}
		if ev.Sequence != wantRevision || ev.Type != "mission.transitioned" {
			t.Fatalf("step %d event = %+v", i, ev)
		}
	}

	events, err := db.Events(ctx, "M-001", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != len(steps) {
		t.Fatalf("events after 1 = %d, want %d", len(events), len(steps))
	}
	for i, ev := range events {
		if ev.Sequence != int64(i+2) {
			t.Fatalf("event %d sequence = %d", i, ev.Sequence)
		}
	}
	last := events[len(events)-1]
	if last.Payload["to"] != string(mission.Failed) || last.Payload["from"] != string(mission.Verifying) {
		t.Fatalf("last payload = %+v", last.Payload)
	}
}

func TestRejectedTransitionLeavesNoTrace(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	create(t, db, "M-001")

	if _, _, err := db.Transition(ctx, "M-001", 1, mission.Succeeded, "", at); !errors.Is(err, store.ErrInvalidTransition) {
		t.Fatalf("error = %v", err)
	}
	m, err := db.LoadMission(ctx, "M-001")
	if err != nil {
		t.Fatal(err)
	}
	if m.State != mission.Draft || m.Revision != 1 {
		t.Fatalf("mission changed: %+v", m)
	}
	events, err := db.Events(ctx, "M-001", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("events = %+v", events)
	}
}

func TestStaleRevisionIsRejected(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	create(t, db, "M-001")
	if _, _, err := db.Transition(ctx, "M-001", 1, mission.Ready, "", at); err != nil {
		t.Fatal(err)
	}
	if _, _, err := db.Transition(ctx, "M-001", 1, mission.Ready, "", at); !errors.Is(err, store.ErrStaleRevision) {
		t.Fatalf("error = %v", err)
	}
}

func TestConcurrentTransitionsHaveOneWinner(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	create(t, db, "M-001")

	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := db.Transition(ctx, "M-001", 1, mission.Ready, "", at)
			results <- err
		}()
	}
	wg.Wait()
	close(results)

	var ok, stale int
	for err := range results {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, store.ErrStaleRevision):
			stale++
		default:
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if ok != 1 || stale != 1 {
		t.Fatalf("ok = %d, stale = %d", ok, stale)
	}
	m, err := db.LoadMission(ctx, "M-001")
	if err != nil {
		t.Fatal(err)
	}
	if m.Revision != 2 || m.State != mission.Ready {
		t.Fatalf("mission = %+v", m)
	}
	events, _ := db.Events(ctx, "M-001", 0)
	if len(events) != 2 {
		t.Fatalf("events = %d", len(events))
	}
}

func TestReasonRequired(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	create(t, db, "M-001")
	for _, target := range []mission.State{mission.Failed, mission.Cancelled, mission.Blocked, mission.Interrupted} {
		if _, _, err := db.Transition(ctx, "M-001", 1, target, "   ", at); !errors.Is(err, store.ErrReasonRequired) {
			t.Fatalf("%s error = %v", target, err)
		}
	}
}

func TestRestartRestoresState(t *testing.T) {
	db, path := openTemp(t)
	ctx := context.Background()
	create(t, db, "M-001")
	if _, _, err := db.Transition(ctx, "M-001", 1, mission.Ready, "", at); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	m, err := reopened.LoadMission(ctx, "M-001")
	if err != nil {
		t.Fatal(err)
	}
	if m.State != mission.Ready || m.Revision != 2 {
		t.Fatalf("mission = %+v", m)
	}
	events, err := reopened.Events(ctx, "M-001", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 {
		t.Fatalf("events = %d", len(events))
	}
}

func TestUnknownMission(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	if _, err := db.LoadMission(ctx, "M-404"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("error = %v", err)
	}
	if _, err := db.Events(ctx, "M-404", 0); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("error = %v", err)
	}
	if _, _, err := db.Transition(ctx, "M-404", 1, mission.Ready, "", at); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("error = %v", err)
	}
}

func TestTaskGraph(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	create(t, db, "M-001")

	add := func(id string, needs ...string) mission.Event {
		t.Helper()
		deps := make([]mission.Dependency, 0, len(needs))
		for _, need := range needs {
			deps = append(deps, mission.Dependency{TaskID: id, PrerequisiteID: need})
		}
		ev, err := db.AddTask(ctx, "M-001", mission.Task{ID: id, ContractDigest: "sha256:abc"}, deps, at)
		if err != nil {
			t.Fatalf("add %s: %v", id, err)
		}
		return ev
	}

	add("T-0")
	add("T-1", "T-0")
	add("T-2", "T-0")
	add("T-3", "T-1", "T-2")

	tasks, deps, err := db.Tasks(ctx, "M-001")
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 4 || len(deps) != 4 {
		t.Fatalf("tasks = %d, deps = %d", len(tasks), len(deps))
	}
	order, err := db.ValidateDAG(ctx, "M-001")
	if err != nil {
		t.Fatal(err)
	}
	if len(order) != 4 || order[0] != "T-0" || order[3] != "T-3" {
		t.Fatalf("order = %v", order)
	}

	events, err := db.Events(ctx, "M-001", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 4 || events[0].Type != "task.created" {
		t.Fatalf("events = %+v", events)
	}
	if events[3].TaskID != "T-3" {
		t.Fatalf("last event task = %q", events[3].TaskID)
	}
}

func TestTaskRejections(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	create(t, db, "M-001")
	if _, err := db.AddTask(ctx, "M-001", mission.Task{ID: "T-0"}, nil, at); err != nil {
		t.Fatal(err)
	}

	if _, err := db.AddTask(ctx, "M-001", mission.Task{ID: "T-0"}, nil, at); !errors.Is(err, store.ErrTaskExists) {
		t.Fatalf("duplicate error = %v", err)
	}
	if _, err := db.AddTask(ctx, "M-001", mission.Task{ID: "T-1"},
		[]mission.Dependency{{TaskID: "T-1", PrerequisiteID: "T-9"}}, at); !errors.Is(err, mission.ErrMissingTask) {
		t.Fatalf("missing prerequisite error = %v", err)
	}
	if _, err := db.AddTask(ctx, "M-001", mission.Task{ID: "T-1"},
		[]mission.Dependency{{TaskID: "T-1", PrerequisiteID: "T-1"}}, at); !errors.Is(err, mission.ErrSelfDependency) {
		t.Fatalf("self dependency error = %v", err)
	}
	if _, err := db.AddTask(ctx, "M-001", mission.Task{ID: "T-1"},
		[]mission.Dependency{
			{TaskID: "T-1", PrerequisiteID: "T-0"},
			{TaskID: "T-1", PrerequisiteID: "T-0"},
		}, at); !errors.Is(err, mission.ErrDuplicateDependency) {
		t.Fatalf("duplicate dependency error = %v", err)
	}

	tasks, deps, err := db.Tasks(ctx, "M-001")
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 1 || len(deps) != 0 {
		t.Fatalf("partial writes: tasks = %+v, deps = %+v", tasks, deps)
	}

	if _, _, err := db.Transition(ctx, "M-001", 1, mission.Ready, "", at); err != nil {
		t.Fatal(err)
	}
	if _, err := db.AddTask(ctx, "M-001", mission.Task{ID: "T-1"}, nil, at); err != nil {
		t.Fatalf("Ready should allow tasks: %v", err)
	}
	if _, _, err := db.Transition(ctx, "M-001", 2, mission.Running, "", at); err != nil {
		t.Fatal(err)
	}
	if _, err := db.AddTask(ctx, "M-001", mission.Task{ID: "T-2"}, nil, at); !errors.Is(err, store.ErrMissionState) {
		t.Fatalf("Running error = %v", err)
	}
}

func TestCreateMissionBoundaryValidation(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	valid := newMission(t, "M-001")
	cases := map[string]func(m *mission.Mission){
		"empty id":      func(m *mission.Mission) { m.ID = "" },
		"bad id":        func(m *mission.Mission) { m.ID = "-M" },
		"bad state":     func(m *mission.Mission) { m.State = mission.Ready },
		"revision 0":    func(m *mission.Mission) { m.Revision = 0 },
		"revision 2":    func(m *mission.Mission) { m.Revision = 2 },
		"schema":        func(m *mission.Mission) { m.SchemaVersion = "2" },
		"empty goal":    func(m *mission.Mission) { m.Goal.Statement = "" },
		"no criteria":   func(m *mission.Mission) { m.Goal.Criteria = nil },
		"bad criterion": func(m *mission.Mission) { m.Goal.Criteria[0].ID = ".C" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			m := valid
			m.Goal.Criteria = append([]mission.Criterion(nil), valid.Goal.Criteria...)
			mutate(&m)
			if _, err := db.CreateMission(ctx, m); !errors.Is(err, mission.ErrInvalidMission) {
				t.Fatalf("error = %v, want ErrInvalidMission", err)
			}
		})
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM missions`); n != 0 {
		t.Fatalf("invalid missions stored: %d", n)
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM events`); n != 0 {
		t.Fatalf("invalid missions wrote events: %d", n)
	}
}

func TestAddTaskBoundaryErrorsAreTyped(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	create(t, db, "M-001")
	if _, err := db.AddTask(ctx, "M-001", mission.Task{ID: "-T"}, nil, at); !errors.Is(err, mission.ErrInvalidTask) {
		t.Fatalf("bad task id error = %v", err)
	}
	if _, err := db.AddTask(ctx, "M-001", mission.Task{ID: "T-0", State: "done"}, nil, at); !errors.Is(err, mission.ErrInvalidTaskState) {
		t.Fatalf("bad task state error = %v", err)
	}
	if _, err := db.AddTask(ctx, "M-001", mission.Task{ID: "T-0"},
		[]mission.Dependency{{TaskID: "T-1", PrerequisiteID: "T-0"}}, at); !errors.Is(err, mission.ErrInvalidDependency) {
		t.Fatalf("mismatched dependency error = %v", err)
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM tasks`); n != 0 {
		t.Fatalf("invalid task stored: %d", n)
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM events WHERE type = 'task.created'`); n != 0 {
		t.Fatalf("invalid task wrote events: %d", n)
	}
}
