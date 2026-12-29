package cli

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/policy"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"github.com/Y4NN777/7codagents-orch/internal/workspace"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

func bindPolicy(path string, constraints []string) ([]string, error) {
	for _, c := range constraints {
		if strings.HasPrefix(strings.TrimSpace(c), "policy:") {
			return nil, usagef("reserved constraint, use --policy")
		}
	}
	if path == "" {
		return constraints, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, usagef("policy: %v", err)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 65537))
	if err != nil {
		return nil, usagef("policy: %v", err)
	}
	p, err := policy.Parse(b)
	if err != nil {
		return nil, usagef("policy: %v", err)
	}
	bound := p.Bind()
	if _, err := policy.Load([]string{bound}); err != nil {
		return nil, usagef("invalid normalized policy")
	}
	return append(constraints, bound), nil
}

// Evaluate before copying anything. SQLite rechecks the actual input,
// revision and attempt number before opening the attempt.
func prepareWorkspace(st store.Store, m mission.Mission, src, dest, resource, authorization string, timeout time.Duration, isolated bool, batch *batchScope, details ...string) (workspace.Workspace, store.HostWorkspace, error) {
	return prepareTurn(st, m, src, dest, resource, authorization, timeout, isolated, batch, false, details...)
}
func prepareTurn(st store.Store, m mission.Mission, src, dest, resource, authorization string, timeout time.Duration, isolated bool, batch *batchScope, resume bool, details ...string) (workspace.Workspace, store.HostWorkspace, error) {
	var ws workspace.Workspace
	var input store.HostWorkspace
	p, err := policy.Load(m.Goal.Constraints)
	if err != nil {
		return ws, input, storeError(err)
	}
	if p == nil && (authorization != "" || resource == "mixed" || batch != nil) {
		return ws, input, storeError(policy.ErrDenied)
	}
	if resume {
		src = dest
	}
	if p != nil {
		if !resume {
			src, dest, err = workspace.ValidatePaths(src, dest)
		}
		if err != nil {
			return ws, input, workspaceError(err)
		}
		attempts, err := st.Attempts(context.Background(), m.ID)
		if err != nil {
			return ws, input, storeError(err)
		}
		// JSON replaces malformed UTF-8. Never approve a lossy representation.
		fields := append([]string{src, dest, m.ID}, details...)
		for _, field := range fields {
			if !utf8.ValidString(field) {
				return ws, input, storeError(policy.ErrDenied)
			}
		}
		data, _ := json.Marshal(fields)
		digest, err := workspace.ArtifactDigest(src)
		if err != nil {
			return ws, input, workspaceError(err)
		}
		r := policy.Request{Actor: policy.Operator, Action: policy.Launch, Resource: resource, Mission: m.ID, Revision: m.Revision, Workspace: dest, Input: digest, Subject: fmt.Sprintf("%x", sha256.Sum256(data)), Attempt: len(attempts) + 1, Timeout: timeout, Isolated: isolated, Authorization: authorization}
		if batch != nil {
			r.Graph, r.Parallel = batch.graph, batch.parallel
		}
		d := p.Decide(r)
		switch d.Effect {
		case policy.Approve:
			return ws, input, &codedError{code: ExitBlocked, kind: "approval_required", err: fmt.Errorf("review launch for %s revision %d then repeat with --authorize %s", m.ID, m.Revision, d.Digest)}
		case policy.Allow:
			input.Request = &r
		default:
			return ws, input, storeError(policy.ErrDenied)
		}
	}
	if resume {
		ws.Root = dest
		input.Root = dest
		input.Digest, err = workspace.ArtifactDigest(dest)
		if err != nil {
			return ws, input, workspaceError(err)
		}
		return ws, input, nil
	}
	ws, err = workspace.Materialize(src, dest)
	if err != nil {
		return ws, input, workspaceError(err)
	}
	input.Root = ws.Root
	if p != nil || resource == "codex" || resource == "claude-code" {
		input.Revision = ws.Revision
		input.Digest, err = workspace.ArtifactDigest(ws.Root)
		if err != nil {
			_ = ws.Remove()
			return ws, input, workspaceError(err)
		}
	}
	return ws, input, nil
}
