// Package coordination schedules a bounded task graph over pinned local scripts.
package coordination

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"golang.org/x/sys/unix"
)

const maxScript = 64 << 10
const maxTasks = 32
const MaxParallel = 8
const maxOutput = 1 << 20

var (
	ErrPlan  = errors.New("invalid task plan")
	contract = regexp.MustCompile(`^v1:([A-Za-z0-9][A-Za-z0-9._-]{0,63}):([a-f0-9]{64}):([a-f0-9]{64})$`)
)

type assignment struct {
	id, output, expected string
	script               []byte
	needs                []string
}
type Plan struct {
	tasks []assignment
	limit int
}

func script(root *os.File, id string) ([]byte, error) {
	fd, err := unix.Openat2(int(root.Fd()), "tasks/"+id+".sh", &unix.OpenHow{Flags: unix.O_RDONLY | unix.O_CLOEXEC | unix.O_NONBLOCK, Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_XDEV})
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), id)
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxScript {
		return nil, ErrPlan
	}
	b, err := io.ReadAll(io.LimitReader(f, maxScript+1))
	if err != nil || len(b) > maxScript || len(b) == 0 {
		return nil, ErrPlan
	}
	return b, nil
}

// Compile verifies the entire graph before starting a single assignment.
// Each task owns one flat output name. Only declared inputs cross workers.
func Compile(root string, tasks []mission.Task, deps []mission.Dependency, limit int) (Plan, error) {
	if limit < 1 || limit > MaxParallel || len(tasks) == 0 || len(tasks) > maxTasks {
		return Plan{}, ErrPlan
	}
	order, err := mission.ValidateDAG(tasks, deps)
	if err != nil {
		return Plan{}, err
	}
	dir, err := os.Open(root)
	if err != nil {
		return Plan{}, err
	}
	defer dir.Close()
	assignments := map[string]*assignment{}
	owners := map[string]string{}
	for _, t := range tasks {
		fields := contract.FindStringSubmatch(t.ContractDigest)
		if fields == nil || t.State != "Pending" {
			return Plan{}, fmt.Errorf("%w: invalid contract for %s", ErrPlan, t.ID)
		}
		out := fields[1]
		if prior := owners[out]; prior != "" {
			return Plan{}, fmt.Errorf("%w: %s and %s both own %s", ErrPlan, prior, t.ID, out)
		}
		owners[out] = t.ID
		data, err := script(dir, t.ID)
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != fields[2] {
			return Plan{}, fmt.Errorf("%w: missing or changed script for %s", ErrPlan, t.ID)
		}
		assignments[t.ID] = &assignment{id: t.ID, output: out, expected: fields[3], script: data}
	}
	for _, d := range deps {
		out := assignments[d.PrerequisiteID].output
		if d.RequiredOutput != "" && d.RequiredOutput != out {
			return Plan{}, fmt.Errorf("%w: %s cannot supply %s", ErrPlan, d.PrerequisiteID, d.RequiredOutput)
		}
		a := assignments[d.TaskID]
		a.needs = append(a.needs, out)
	}
	p := Plan{limit: limit}
	for _, id := range order {
		a := assignments[id]
		sort.Strings(a.needs)
		p.tasks = append(p.tasks, *a)
	}
	return p, nil
}
