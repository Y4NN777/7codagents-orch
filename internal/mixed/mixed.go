// Package mixed implements a bounded, offline two-operation fixture.
package mixed

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/Y4NN777/7codagents-orch/internal/policy"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

func ValidateChain(chain []string) error {
	if len(chain) != 2 || chain[0] == "" || chain[1] == "" || chain[0] == chain[1] {
		return fmt.Errorf("%w: require one distinct child", policy.ErrDenied)
	}
	return nil
}

type operation struct{ mode, action, resource string }

var plan = []operation{{"A", policy.Delegate, "fixture.uppercase"}, {"B", policy.Invoke, "file.digest"}}

func authorize(p policy.Profile, r policy.Request, session string) ([]string, error) {
	if err := ValidateChain([]string{r.Mission, session}); err != nil {
		return nil, err
	}
	var digests []string
	for _, op := range plan {
		q := r
		q.Actor, q.Action, q.Resource, q.Authorization = policy.Controller, op.action, op.resource, ""
		q.Subject += "/" + session
		d := p.Decide(q)
		if d.Effect != policy.Allow {
			return nil, fmt.Errorf("%w: %s", policy.ErrDenied, op.resource)
		}
		digests = append(digests, d.Digest)
	}
	return digests, nil
}

type Journal func(string, map[string]any) error

// Execute checks both grants before dispatch. Prepared is durable before
// each effect. A missing completion is never permission to replay.
func Execute(ctx context.Context, p policy.Profile, r policy.Request, session string, emit Journal) error {
	digests, err := authorize(p, r, session)
	if err != nil {
		return err
	}
	output := filepath.Join(r.Workspace, "output.txt")
	var expected string
	for i, op := range plan {
		if err := ctx.Err(); err != nil {
			return err
		}
		payload := map[string]any{"version": 1, "operation_id": fmt.Sprintf("%s-run-%d-%s", r.Mission, r.Attempt, op.mode), "session": session, "mode": op.mode, "action": op.action, "resource": op.resource, "policy_digest": digests[i]}
		if err := emit("operation.prepared", payload); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		var digest string
		switch op.action {
		case policy.Delegate:
			in, err := read(filepath.Join(r.Workspace, "input.txt"))
			if err != nil {
				return err
			}
			result := fixtureAgent{}.Run(assignment{ID: session, Input: in})
			if result.ID != session || len(result.Output) > limit {
				return errors.New("invalid child result")
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			f, err := os.OpenFile(output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
			if err != nil {
				return err
			}
			_, err = f.Write(result.Output)
			closeErr := f.Close()
			if err != nil || closeErr != nil {
				return errors.Join(err, closeErr)
			}
			expected = fingerprint(result.Output)
			digest = expected
		case policy.Invoke:
			data, err := read(output)
			if err != nil {
				return err
			}
			digest = fingerprint(data)
			if digest != expected {
				return errors.New("output changed")
			}
		default:
			return policy.ErrDenied
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		completed := make(map[string]any, len(payload)+1)
		for k, v := range payload {
			completed[k] = v
		}
		completed["digest"] = digest
		if err := emit("operation.completed", completed); err != nil {
			return err
		}
	}
	return ctx.Err()
}

// The child receives bytes only. It has no tool, filesystem or policy handle.
type assignment struct {
	ID    string
	Input []byte
}
type result struct {
	ID     string
	Output []byte
}
type fixtureAgent struct{}

func (fixtureAgent) Run(a assignment) result { return result{a.ID, bytes.ToUpper(a.Input)} }
func fingerprint(data []byte) string         { return fmt.Sprintf("sha256:%x", sha256.Sum256(data)) }

const limit = 1 << 20

func read(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("expected regular file up to 1 MiB")
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) != info.Size() {
		return nil, errors.New("file changed during read")
	}
	return b, nil
}

// Digest reads one regular workspace leaf with the fixture's size limit.
func Digest(root, name string) (string, error) {
	if !filepath.IsLocal(name) || filepath.Base(name) != name || name == "." || name == ".orch-workspace" {
		return "", policy.ErrDenied
	}
	b, err := read(filepath.Join(root, name))
	if err != nil {
		return "", err
	}
	return fingerprint(b), nil
}
