//go:build live

package claude_test

import (
	"testing"

	"github.com/Y4NN777/7codagents-orch/internal/host/claude"
	"github.com/Y4NN777/7codagents-orch/internal/host/hosttest"
)

// TestLiveSmoke is the opt-in live Claude smoke. It is compiled only with
// -tags live and refuses to run without scripts/live-smoke.sh's explicit
// environment opt-in. No check or default test run invokes it.
func TestLiveSmoke(t *testing.T) {
	cfg := hosttest.LiveSmokeConfig(t, "claude")
	h := claude.New(claude.Options{
		IsolationPath: cfg.IsolationPath,
		Env:           cfg.LaunchEnv(t),
	})
	hosttest.RunLiveSmoke(t, cfg, h)
}
