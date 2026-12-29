package coordination

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
)

type Event struct {
	Task, Phase, Output, Digest string
}
type Journal func(Event) error
type worker func(context.Context, assignment, map[string][]byte) ([]byte, error)
type result struct {
	task assignment
	data []byte
	err  error
}

// Only the scheduler accesses shared outputs and the journal. Each worker
// receives private copies of its declared, verified inputs. After failure,
// cancel siblings and drain every running assignment before returning.
func (p Plan) run(parent context.Context, work worker, emit Journal) (map[string][]byte, error) {
	if p.limit < 1 || len(p.tasks) == 0 {
		return nil, ErrPlan
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	outputs := make(map[string][]byte)
	launched := make(map[string]bool)
	results := make(chan result, p.limit)
	active := 0
	var failure error
	for len(outputs) < len(p.tasks) {
		if failure == nil {
			failure = ctx.Err()
		}
		for _, task := range p.tasks {
			if active == p.limit || failure != nil {
				break
			}
			if launched[task.id] {
				continue
			}
			ready := true
			for _, name := range task.needs {
				if _, ok := outputs[name]; !ok {
					ready = false
					break
				}
			}
			if !ready {
				continue
			}
			inputs := map[string][]byte{}
			for _, name := range task.needs {
				inputs[name] = bytes.Clone(outputs[name])
			}
			if err := emit(Event{Task: task.id, Phase: "started", Output: task.output}); err != nil {
				failure = err
				break
			}
			launched[task.id] = true
			active++
			go func(a assignment) {
				data, err := work(ctx, a, inputs)
				results <- result{task: a, data: data, err: err}
			}(task)
		}
		if failure != nil {
			cancel()
		}
		if active == 0 {
			if failure == nil {
				failure = ErrPlan
			}
			return nil, failure
		}
		r := <-results
		active--
		phase := "verified"
		digest := ""
		if r.err == nil {
			digest = fmt.Sprintf("%x", sha256.Sum256(r.data))
			if len(r.data) > maxOutput || digest != r.task.expected {
				r.err = errors.New("output does not match the contract")
			}
		}
		if r.err != nil {
			phase = "failed"
			if failure == nil {
				failure = fmt.Errorf("task %s: %w", r.task.id, r.err)
			}
		}
		if err := emit(Event{Task: r.task.id, Phase: phase, Output: r.task.output, Digest: digest}); err != nil && failure == nil {
			failure = err
		}
		if failure == nil {
			outputs[r.task.output] = r.data
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return outputs, nil
}
