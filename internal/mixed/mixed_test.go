package mixed

import (
	"context"
	"errors"
	"github.com/Y4NN777/7codagents-orch/internal/policy"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDelegation(t *testing.T) {
	for _, chain := range [][]string{{"root", "root"}, {"root", "child", "nested"}, {"root", ""}} {
		if ValidateChain(chain) == nil {
			t.Fatal(chain)
		}
	}
	if err := ValidateChain([]string{"root", "child"}); err != nil {
		t.Fatal(err)
	}
}
func TestMixed(t *testing.T) {
	root := t.TempDir()
	p := policy.Profile{Version: 1, WorkspaceRoot: filepath.Dir(root), TimeoutSeconds: 10, MaxAttempts: 1, Rules: []policy.Rule{
		{Actor: policy.Controller, Action: policy.Delegate, Resource: "fixture.uppercase", Effect: policy.Allow},
		{Actor: policy.Controller, Action: policy.Invoke, Resource: "file.digest", Effect: policy.Allow},
	}}
	r := policy.Request{Mission: "M", Revision: 2, Workspace: root, Timeout: time.Second, Input: "base", Attempt: 1, Subject: "fixture"}
	if err := os.WriteFile(filepath.Join(root, "input.txt"), []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	var events []string
	emit := func(event string, payload map[string]any) error { events = append(events, event); return nil }
	deny := p
	deny.Rules = p.Rules[:1]
	if err := Execute(context.Background(), deny, r, "child", emit); !errors.Is(err, policy.ErrDenied) || len(events) != 0 {
		t.Fatal(events, err)
	}
	broken := func(string, map[string]any) error { return errors.New("journal failed") }
	if err := Execute(context.Background(), p, r, "child", broken); err == nil {
		t.Fatal("journal bypass")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Execute(ctx, p, r, "child", emit); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := Execute(context.Background(), p, r, "child", emit); err != nil || len(events) != 4 {
		t.Fatal(events, err)
	}
	if err := Execute(context.Background(), p, r, "child", emit); err == nil {
		t.Fatal("overwrote existing output")
	}
}
