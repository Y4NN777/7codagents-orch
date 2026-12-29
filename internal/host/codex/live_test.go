//go:build live

package codex_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Y4NN777/7codagents-orch/internal/host/codex"
	"github.com/Y4NN777/7codagents-orch/internal/host/hosttest"
)

func liveCodexHost(t *testing.T, cfg hosttest.LiveConfig) *codex.Host {
	t.Helper()
	return codex.New(codex.Options{
		IsolationPath: cfg.IsolationPath,
		SingleResume:  os.Getenv("ORCH_LIVE_SMOKE_RESUME") == "1",
		Env:           cfg.LaunchEnv(t),
		StateSource:   liveCodexHome(t),
		StateRoot:     strings.TrimSpace(os.Getenv("ORCH_LIVE_SMOKE_CODEX_STATE_ROOT")),
	})
}

// liveCodexHome resolves the source Codex home explicitly: the live-smoke
// override, CODEX_HOME, or ~/.codex when present. It never falls back to an
// unrelated directory.
func liveCodexHome(t *testing.T) string {
	t.Helper()
	if configured := strings.TrimSpace(os.Getenv("ORCH_LIVE_SMOKE_CODEX_HOME")); configured != "" {
		return configured
	}
	if configured := strings.TrimSpace(os.Getenv("CODEX_HOME")); configured != "" {
		return configured
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	candidate := filepath.Join(home, ".codex")
	if info, err := os.Stat(candidate); err == nil && info.IsDir() {
		return candidate
	}
	return ""
}

// TestLiveCheck is the free local preflight for Codex: probe, boundary
// verification and a disposable writable CODEX_HOME check. It makes no
// provider call; only scripts/live-smoke.sh --check runs it.
func TestLiveCheck(t *testing.T) {
	cfg := hosttest.LiveCheckConfig(t, "codex")
	hosttest.RunLiveCheck(t, cfg, liveCodexHost(t, cfg))
}

// TestLiveSmoke is the opt-in live Codex smoke. It is compiled only with
// -tags live and refuses to run without scripts/live-smoke.sh's explicit
// environment opt-in. No check or default test run invokes it.
func TestLiveSmoke(t *testing.T) {
	cfg := hosttest.LiveSmokeConfig(t, "codex")
	hosttest.RunLiveSmoke(t, cfg, liveCodexHost(t, cfg))
}
