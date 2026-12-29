// Package provider runs the two bounded v1 capabilities in disposable processes.
package provider

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/execution"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
)

const (
	Upper  = "delegate.uppercase"
	Digest = "direct.sha256"
)

var ErrUnavailable = errors.New("provider unavailable or incompatible")
var ErrResult = errors.New("provider result unverified")

type Adapter struct {
	script string
	docker bool
}

func New(data []byte) (Adapter, error) {
	if len(data) > 65536 || !strings.HasPrefix(string(data), "# orch-provider-v1\n") || len(data) <= len("# orch-provider-v1\n") {
		return Adapter{}, ErrUnavailable
	}
	return Adapter{script: string(data)}, nil
}
func hash(data string) string { return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(data))) }

// NewDocker is explicit. Local authorizations never transfer to a container.
func NewDocker(data []byte) (Adapter, error) {
	a, err := New(data)
	if err != nil {
		return Adapter{}, err
	}
	a.docker = true
	return a, nil
}
func (p Adapter) Docker() bool { return p.docker }
func (p Adapter) Fingerprint() string {
	if p.docker {
		return hash("docker-v1\x00" + execution.DockerImage + "\x00" + p.script)
	}
	return hash(p.script)
}

// Compare every output byte during streaming. Never retain provider diagnostics.
type verifier struct {
	remaining string
	stop      context.CancelFunc
}

func (v *verifier) Write(b []byte) (int, error) {
	if !strings.HasPrefix(v.remaining, string(b)) {
		v.stop()
		return 0, ErrResult
	}
	v.remaining = v.remaining[len(b):]
	return len(b), nil
}

// Expected computes the v1 tool contract without invoking an adapter.
func Expected(tool, input string) (string, error) {
	if len(input) > 1<<20 {
		return "", ErrUnavailable
	}
	var expected string
	switch tool {
	case Upper:
		b := []byte(input)
		for i, c := range b {
			if c >= 'a' && c <= 'z' {
				b[i] = c - 'a' + 'A'
			}
		}
		expected = string(b)
	case Digest:
		expected = hash(input)
	default:
		return "", ErrUnavailable
	}
	return expected, nil
}

func (p Adapter) Call(parent context.Context, root, id, tool, input string) (string, error) {
	if _, ok := parent.Deadline(); !ok || !mission.ValidID(id) || len(input) > 1<<20 || p.script == "" {
		return "", ErrUnavailable
	}
	if err := parent.Err(); err != nil {
		return "", err
	}
	expected, err := Expected(tool, input)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	v := &verifier{remaining: expected, stop: cancel}
	if p.docker {
		job := execution.DockerJob{Operation: id, Script: p.script, Tool: tool, Input: input}
		err = job.Run(ctx, v)
		if errors.Is(err, execution.ErrContainerUnknown) {
			return "", err
		}
		if parent.Err() != nil {
			return "", parent.Err()
		}
		if err != nil || ctx.Err() != nil || v.remaining != "" {
			return "", ErrResult
		}
		return expected, nil
	}
	dir, err := os.MkdirTemp(root, "operation-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	for name, data := range map[string]string{"provider.sh": p.script, "input": input} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			return "", err
		}
	}
	args := execution.IsolatedBash("/usr/bin/bwrap", dir, "provider.sh")
	args = append(args, tool, id)
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	cmd.Stdout = v
	cmd.WaitDelay = time.Second
	if err := cmd.Start(); err != nil {
		return "", ErrUnavailable
	}
	err = cmd.Wait()
	if parent.Err() != nil {
		return "", parent.Err()
	}
	if err != nil || ctx.Err() != nil || v.remaining != "" {
		return "", ErrResult
	}
	return expected, nil
}
