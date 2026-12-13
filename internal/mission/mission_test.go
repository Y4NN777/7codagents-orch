package mission

import (
	"errors"
	"testing"
	"time"
)

func validGoal() Goal {
	return Goal{
		Statement: "Ship the fixture greeting",
		Criteria: []Criterion{
			{ID: "C-1", Statement: "acceptance script passes", Mandatory: true},
		},
	}
}

func TestNewMissionDefaults(t *testing.T) {
	at := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	m, err := New("M-001", validGoal(), at)
	if err != nil {
		t.Fatal(err)
	}
	if m.State != Draft || m.Revision != 1 || m.SchemaVersion != "1" {
		t.Fatalf("mission = %+v", m)
	}
	if !m.CreatedAt.Equal(at) {
		t.Fatalf("created_at = %v", m.CreatedAt)
	}
}

func TestNewMissionRejectsBadInput(t *testing.T) {
	now := time.Now()
	cases := map[string]struct {
		id   string
		goal Goal
	}{
		"empty id":        {id: "", goal: validGoal()},
		"bad id":          {id: "-M", goal: validGoal()},
		"no statement":    {id: "M-1", goal: Goal{Criteria: validGoal().Criteria}},
		"no criteria":     {id: "M-1", goal: Goal{Statement: "x"}},
		"empty criterion": {id: "M-1", goal: Goal{Statement: "x", Criteria: []Criterion{{ID: "C-1"}}}},
		"bad criterion":   {id: "M-1", goal: Goal{Statement: "x", Criteria: []Criterion{{ID: "C 1", Statement: "y"}}}},
		"duplicate": {id: "M-1", goal: Goal{Statement: "x", Criteria: []Criterion{
			{ID: "C-1", Statement: "a"}, {ID: "C-1", Statement: "b"},
		}}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := New(tc.id, tc.goal, now); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestStateMachineEdges(t *testing.T) {
	accepted := [][2]State{
		{Draft, Ready},
		{Ready, Running},
		{Running, WaitingApproval},
		{WaitingApproval, Running},
		{Running, Verifying},
		{Verifying, Running},
		{Verifying, Succeeded},
		{Running, Interrupted},
		{Interrupted, Ready},
		{Running, Blocked},
		{Blocked, Ready},
		{Running, Failed},
		{Verifying, Failed},
		{Running, Cancelled},
		{WaitingApproval, Cancelled},
		{Interrupted, Cancelled},
	}
	for _, edge := range accepted {
		if !CanTransition(edge[0], edge[1]) {
			t.Errorf("expected %s → %s to be accepted", edge[0], edge[1])
		}
	}
	rejected := [][2]State{
		{Draft, Running},
		{Ready, Succeeded},
		{Succeeded, Ready},
		{Failed, Running},
		{Cancelled, Draft},
		{Blocked, Running},
		{Verifying, WaitingApproval},
		{Draft, Draft},
	}
	for _, edge := range rejected {
		if CanTransition(edge[0], edge[1]) {
			t.Errorf("expected %s → %s to be rejected", edge[0], edge[1])
		}
	}
}

func TestRequiresReason(t *testing.T) {
	for _, s := range []State{Interrupted, Blocked, Failed, Cancelled} {
		if !RequiresReason(s) {
			t.Errorf("%s should require a reason", s)
		}
	}
	for _, s := range []State{Draft, Ready, Running, WaitingApproval, Verifying, Succeeded} {
		if RequiresReason(s) {
			t.Errorf("%s should not require a reason", s)
		}
	}
}

func TestParseStateIsExact(t *testing.T) {
	if _, err := ParseState("ready"); err == nil {
		t.Fatal("lower-case state must be rejected")
	}
	if s, err := ParseState("WaitingApproval"); err != nil || s != WaitingApproval {
		t.Fatalf("state = %v, err = %v", s, err)
	}
}

func TestValidateDAGOrderAndErrors(t *testing.T) {
	tasks := []Task{{ID: "T-0"}, {ID: "T-1"}, {ID: "T-2"}, {ID: "T-3"}}
	deps := []Dependency{
		{TaskID: "T-2", PrerequisiteID: "T-0"},
		{TaskID: "T-3", PrerequisiteID: "T-2"},
		{TaskID: "T-1", PrerequisiteID: "T-0"},
	}
	order, err := ValidateDAG(tasks, deps)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"T-0", "T-1", "T-2", "T-3"}
	if len(order) != len(want) {
		t.Fatalf("order = %v", order)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("order = %v, want %v", order, want)
		}
	}

	cycle := append(append([]Dependency(nil), deps...), Dependency{TaskID: "T-0", PrerequisiteID: "T-3"})
	if _, err := ValidateDAG(tasks, cycle); !errors.Is(err, ErrCycle) {
		t.Fatalf("cycle error = %v", err)
	}
	if _, err := ValidateDAG(tasks, []Dependency{{TaskID: "T-0", PrerequisiteID: "T-0"}}); !errors.Is(err, ErrSelfDependency) {
		t.Fatalf("self error = %v", err)
	}
	if _, err := ValidateDAG(tasks, []Dependency{{TaskID: "T-9", PrerequisiteID: "T-0"}}); !errors.Is(err, ErrMissingTask) {
		t.Fatalf("missing target error = %v", err)
	}
	if _, err := ValidateDAG(tasks, []Dependency{{TaskID: "T-0", PrerequisiteID: "T-9"}}); !errors.Is(err, ErrMissingTask) {
		t.Fatalf("missing prerequisite error = %v", err)
	}
	duplicate := []Dependency{{TaskID: "T-1", PrerequisiteID: "T-0"}, {TaskID: "T-1", PrerequisiteID: "T-0"}}
	if _, err := ValidateDAG(tasks, duplicate); !errors.Is(err, ErrDuplicateDependency) {
		t.Fatalf("duplicate dependency error = %v", err)
	}
	if _, err := ValidateDAG([]Task{{ID: "T-0"}, {ID: "T-0"}}, nil); !errors.Is(err, ErrDuplicateTask) {
		t.Fatalf("duplicate task error = %v", err)
	}
}

func TestValidateDAGEmpty(t *testing.T) {
	order, err := ValidateDAG(nil, nil)
	if err != nil || len(order) != 0 {
		t.Fatalf("order = %v, err = %v", order, err)
	}
}
