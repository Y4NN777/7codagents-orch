package mission

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Task is a bounded unit of work inside a mission. P0.2 stores identity,
// state and contract digest only; execution arrives with the supervisor.
type Task struct {
	ID             string `json:"task_id"`
	State          string `json:"state"`
	ContractDigest string `json:"contract_digest,omitempty"`
}

// Dependency declares that TaskID requires PrerequisiteID's required output.
type Dependency struct {
	TaskID         string `json:"task_id"`
	PrerequisiteID string `json:"prerequisite_id"`
	RequiredOutput string `json:"required_output,omitempty"`
}

// Dependency-graph errors. Callers match them with errors.Is.
var (
	ErrCycle               = errors.New("dependency cycle")
	ErrMissingTask         = errors.New("unknown task")
	ErrSelfDependency      = errors.New("task depends on itself")
	ErrDuplicateTask       = errors.New("duplicate task")
	ErrDuplicateDependency = errors.New("duplicate dependency")
	ErrInvalidTask         = errors.New("invalid task")
	ErrInvalidTaskState    = errors.New("invalid task state")
	ErrInvalidDependency   = errors.New("invalid dependency")
)

// ValidateDAG checks that tasks and dependencies form a directed acyclic
// graph and returns a deterministic topological order.
func ValidateDAG(tasks []Task, deps []Dependency) ([]string, error) {
	known := make(map[string]bool, len(tasks))
	for _, task := range tasks {
		if !ValidID(task.ID) {
			return nil, fmt.Errorf("%w: invalid task_id %q", ErrInvalidTask, task.ID)
		}
		if known[task.ID] {
			return nil, fmt.Errorf("%w: %q", ErrDuplicateTask, task.ID)
		}
		known[task.ID] = true
	}

	indegree := make(map[string]int, len(tasks))
	edges := make(map[string][]string, len(tasks))
	seenEdge := make(map[[2]string]bool, len(deps))
	for _, dep := range deps {
		if !known[dep.TaskID] {
			return nil, fmt.Errorf("%w: dependency target %q", ErrMissingTask, dep.TaskID)
		}
		if !known[dep.PrerequisiteID] {
			return nil, fmt.Errorf("%w: prerequisite %q", ErrMissingTask, dep.PrerequisiteID)
		}
		if dep.TaskID == dep.PrerequisiteID {
			return nil, fmt.Errorf("%w: %q", ErrSelfDependency, dep.TaskID)
		}
		key := [2]string{dep.TaskID, dep.PrerequisiteID}
		if seenEdge[key] {
			return nil, fmt.Errorf("%w: %s requires %s", ErrDuplicateDependency, dep.TaskID, dep.PrerequisiteID)
		}
		seenEdge[key] = true
		edges[dep.PrerequisiteID] = append(edges[dep.PrerequisiteID], dep.TaskID)
		indegree[dep.TaskID]++
	}

	ready := make([]string, 0, len(tasks))
	for _, task := range tasks {
		if indegree[task.ID] == 0 {
			ready = append(ready, task.ID)
		}
	}
	sort.Strings(ready)

	order := make([]string, 0, len(tasks))
	for len(ready) > 0 {
		id := ready[0]
		ready = ready[1:]
		order = append(order, id)
		next := append([]string(nil), edges[id]...)
		sort.Strings(next)
		for _, dependent := range next {
			indegree[dependent]--
			if indegree[dependent] == 0 {
				ready = append(ready, dependent)
				sort.Strings(ready)
			}
		}
	}
	if len(order) != len(tasks) {
		var blocked []string
		for _, task := range tasks {
			if indegree[task.ID] > 0 {
				blocked = append(blocked, task.ID)
			}
		}
		sort.Strings(blocked)
		return nil, fmt.Errorf("%w involving: %s", ErrCycle, strings.Join(blocked, ", "))
	}
	return order, nil
}

// GraphDigest binds an ordered store snapshot, including contract digests
// and requested outputs. Task edits can occur without a mission revision bump.
func GraphDigest(tasks []Task, deps []Dependency) string {
	data, _ := json.Marshal([]any{tasks, deps})
	return fmt.Sprintf("sha256:%x", sha256.Sum256(data))
}
