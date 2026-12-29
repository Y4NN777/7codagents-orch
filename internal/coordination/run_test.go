package coordination

import (
	"context"
	"errors"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"sync/atomic"
	"testing"
	"time"
)

func fork(t *testing.T) Plan {
	root := t.TempDir()
	tasks := []mission.Task{
		fixture(t, root, "a", "one", "printf A", "A"),
		fixture(t, root, "b", "two", "printf B", "B"),
		fixture(t, root, "c", "both", "cat one two", "AB"),
	}
	p, err := Compile(root, tasks, []mission.Dependency{{TaskID: "c", PrerequisiteID: "b"}, {TaskID: "c", PrerequisiteID: "a"}}, 2)
	if err != nil {
		t.Fatal(err)
	}
	return p
}
func TestFanIn(t *testing.T) {
	p := fork(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var active atomic.Int32
	ready := make(chan struct{})
	run := func(ctx context.Context, a assignment, inputs map[string][]byte) ([]byte, error) {
		if a.id == "c" {
			if active.Load() != 0 || len(inputs) != 2 {
				return nil, errors.New("early dispatch")
			}
			return append(inputs["one"], inputs["two"]...), nil
		}
		if len(inputs) != 0 {
			return nil, errors.New("unrelated inputs")
		}
		if active.Add(1) == 2 {
			close(ready)
		}
		defer active.Add(-1)
		select {
		case <-ready:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if a.id == "a" {
			return []byte("A"), nil
		}
		return []byte("B"), nil
	}
	var seen []string
	outputs, err := p.run(ctx, run, func(e Event) error { seen = append(seen, e.Task+e.Phase); return nil })
	if err != nil || string(outputs["both"]) != "AB" || len(seen) != 6 || seen[4] != "cstarted" {
		t.Fatal(outputs, err, seen)
	}
}
func TestBadOutputAndJournal(t *testing.T) {
	p := fork(t)
	for _, failLog := range []bool{false, true} {
		var started atomic.Int32
		run := func(ctx context.Context, a assignment, inputs map[string][]byte) ([]byte, error) {
			started.Add(1)
			if a.id == "c" {
				t.Error("ran dependent after mismatch")
			}
			return []byte("wrong"), nil
		}
		outputs, err := p.run(context.Background(), run, func(e Event) error {
			if failLog {
				return errors.New("storage")
			}
			return nil
		})
		if err == nil || outputs != nil || failLog && started.Load() != 0 {
			t.Fatal(err, outputs)
		}
	}
}
