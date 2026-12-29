// Package workflow composes bounded, typed transformations of inline data.
package workflow

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/policy"
	"github.com/Y4NN777/7codagents-orch/internal/provider"
)

const limit = 1 << 20

var ErrInvalid = errors.New("invalid workflow or step")
var ErrCheck = errors.New("workflow assertion failed")

type Spec struct {
	Version int    `json:"version"`
	ID      string `json:"id"`
	Input   string `json:"input"`
	Steps   []Step `json:"steps"`
}
type Step struct {
	Tool  string `json:"tool"`
	Match string `json:"match,omitempty"`
	With  string `json:"with,omitempty"`
}
type Result struct {
	Provider  string `json:"provider_digest,omitempty"`
	Operation string `json:"operation_id,omitempty"`
	Action    string `json:"action"`
	Tool      string `json:"tool"`
	Decision  string `json:"decision"`
	Input     string `json:"input_digest"`
	Output    string `json:"output_digest,omitempty"`
}
type Report struct {
	Digest string   `json:"workflow_digest"`
	Steps  []Result `json:"steps"`
	Passed bool     `json:"passed"`
}

func digest(s string) string { return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(s))) }

func (s Step) valid() bool {
	switch s.Tool {
	case provider.Upper, provider.Digest, "browser-dom":
		return s.Match == "" && s.With == ""
	case "contains", "excludes":
		return s.Match != "" && s.With == ""
	case "replace":
		return s.Match != ""
	default:
		return false
	}
}

func (s Step) apply(ctx context.Context, dir, input string) (string, error) {
	if s.Tool == "browser-dom" {
		return render(ctx, dir, input)
	}
	return s.transform(input)
}

func (s Step) transform(input string) (string, error) {
	switch s.Tool {
	case "contains", "excludes":
		if strings.Contains(input, s.Match) != (s.Tool == "contains") {
			return "", ErrCheck
		}
		return input, nil
	case "replace":
		if !strings.Contains(input, s.Match) {
			return "", ErrCheck
		}
		if len(input)-len(s.Match)+len(s.With) > limit {
			return "", ErrInvalid
		}
		return strings.Replace(input, s.Match, s.With, 1), nil
	}
	return "", ErrInvalid
}

// Run checks all permissions before invoking any tool. Only the previous
// output crosses step boundaries. Reports carry hashes instead of raw text.
func Run(parent context.Context, p policy.Profile, w Spec) (Report, error) {
	return RunWithProvider(parent, p, w, nil, nil)
}

func RunWithProvider(parent context.Context, p policy.Profile, w Spec, adapter *provider.Adapter, reserve func() error) (Report, error) {
	var r Report
	raw, err := json.Marshal(w)
	if err != nil || len(raw) > limit || !mission.ValidID(w.ID) || w.Version != 1 || len(w.Steps) == 0 || len(w.Steps) > 32 {
		return r, ErrInvalid
	}
	r.Digest = digest(string(raw))
	// A timeout before the first step still needs a transmissible report.
	r.Steps = make([]Result, 0, len(w.Steps))
	dir, err := os.MkdirTemp(p.WorkspaceRoot, "orch-flow-")
	if err != nil {
		return r, err
	}
	defer os.RemoveAll(dir)
	timeout := time.Duration(p.TimeoutSeconds) * time.Second
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	decisions := make([]Result, len(w.Steps))
	for i, s := range w.Steps {
		if !s.valid() {
			return r, ErrInvalid
		}
		item := Result{Tool: s.Tool, Action: policy.Invoke}
		resource := s.Tool
		if s.Tool == provider.Upper || s.Tool == provider.Digest {
			if adapter == nil {
				return r, provider.ErrUnavailable
			}
			if s.Tool == provider.Upper {
				item.Action = policy.Delegate
			}
			item.Provider = adapter.Fingerprint()
			resource += "@" + item.Provider
			item.Operation = fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s/%s/%d", dir, r.Digest, i))))
		}
		d := p.Decide(policy.Request{Actor: policy.Controller, Action: item.Action, Resource: resource, Mission: w.ID, Revision: 1, Attempt: 1, Timeout: timeout, Workspace: dir, Input: r.Digest, Subject: fmt.Sprintf("step-%d", i+1), Isolated: true})
		if d.Effect != policy.Allow {
			return r, policy.ErrDenied
		}
		item.Decision = d.Digest
		decisions[i] = item
	}
	if reserve != nil {
		if err := reserve(); err != nil {
			return r, err
		}
	}
	value := w.Input
	for i, s := range w.Steps {
		if err := ctx.Err(); err != nil {
			return r, err
		}
		item := decisions[i]
		item.Input = digest(value)
		if item.Operation != "" {
			value, err = adapter.Call(ctx, dir, item.Operation, s.Tool, value)
		} else {
			value, err = s.apply(ctx, dir, value)
		}
		if err == nil {
			err = ctx.Err()
		}
		if err != nil {
			r.Steps = append(r.Steps, item)
			return r, err
		}
		item.Output = digest(value)
		r.Steps = append(r.Steps, item)
	}
	r.Passed = true
	return r, nil
}
