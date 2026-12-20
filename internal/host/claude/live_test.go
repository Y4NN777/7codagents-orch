//go:build live

package claude_test

import (
	"testing"

	"github.com/Y4NN777/7codagents-orch/internal/host/claude"
	"github.com/Y4NN777/7codagents-orch/internal/host/hosttest"
)

func liveClaudeHost(t *testing.T, cfg hosttest.LiveConfig) *claude.Host {
	t.Helper()
	return claude.New(claude.Options{
		IsolationPath: cfg.IsolationPath,
		Env:           cfg.LaunchEnv(t),
	})
}

// TestLiveCheck is the free local preflight for Claude Code: probe and
// boundary verification only. It makes no provider call; only
// scripts/live-smoke.sh --check runs it.
func TestLiveCheck(t *testing.T) {
	cfg := hosttest.LiveCheckConfig(t, "claude")
	hosttest.RunLiveCheck(t, cfg, liveClaudeHost(t, cfg))
}

// TestLiveSmoke is the opt-in live Claude smoke. It is compiled only with
// -tags live and refuses to run without scripts/live-smoke.sh's explicit
// environment opt-in. No check or default test run invokes it.
func TestLiveSmoke(t *testing.T) {
	cfg := hosttest.LiveSmokeConfig(t, "claude")
	hosttest.RunLiveSmoke(t, cfg, liveClaudeHost(t, cfg))
}
