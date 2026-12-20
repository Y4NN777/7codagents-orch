//go:build live

package hosttest

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/host"
)

// This file is the explicit opt-in live smoke harness. It is excluded from
// normal builds and tests by the `live` build tag and double-checks the opt-in
// environment before probing or launching a real host. It makes no live call
// unless invoked through scripts/live-smoke.sh with owner confirmation.

const (
	liveMissionID    = "M-LIVE-SMOKE"
	liveAssignmentID = "A-LIVE-SMOKE"
	livePrompt       = "Reply with exactly ORCH_LIVE_SMOKE_OK and do not call any tools or modify files."
	liveResumePrompt = "Reply with exactly ORCH_LIVE_SMOKE_RESUME_OK and do not call any tools or modify files."
	liveMaxBudgetUSD = 10.0
	liveSafetySlack  = 15 * time.Second
)

var liveEnvKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// LiveConfig is the validated opt-in configuration for one live smoke.
type LiveConfig struct {
	Adapter       string
	Timeout       time.Duration
	BudgetUSD     float64
	IsolationPath string
	EnvKeys       []string
}

// LiveSmokeConfig validates the explicit double opt-in required before any
// live host call. It refuses unless ORCH_LIVE_SMOKE=1,
// ORCH_LIVE_SMOKE_CONFIRM=YES, ORCH_LIVE_SMOKE_ADAPTER matches adapter,
// ORCH_LIVE_SMOKE_BUDGET_USD is within (0,10] and
// ORCH_LIVE_SMOKE_TIMEOUT_SECONDS is within [10,600].
func LiveSmokeConfig(t *testing.T, adapter string) LiveConfig {
	t.Helper()
	if os.Getenv("ORCH_LIVE_SMOKE") != "1" || os.Getenv("ORCH_LIVE_SMOKE_CONFIRM") != "YES" {
		t.Fatal("live smoke refused: explicit ORCH_LIVE_SMOKE=1 and ORCH_LIVE_SMOKE_CONFIRM=YES are required")
	}
	if got := os.Getenv("ORCH_LIVE_SMOKE_ADAPTER"); got != adapter {
		t.Fatalf("live smoke refused: ORCH_LIVE_SMOKE_ADAPTER=%q does not match adapter %q", got, adapter)
	}
	budgetText := strings.TrimSpace(os.Getenv("ORCH_LIVE_SMOKE_BUDGET_USD"))
	if budgetText == "" {
		t.Fatal("live smoke refused: ORCH_LIVE_SMOKE_BUDGET_USD is required")
	}
	budget, err := strconv.ParseFloat(budgetText, 64)
	if err != nil || budget <= 0 || budget > liveMaxBudgetUSD {
		t.Fatalf("live smoke refused: ORCH_LIVE_SMOKE_BUDGET_USD=%q must be in (0,%.0f]", budgetText, liveMaxBudgetUSD)
	}
	timeoutSeconds := 120
	if raw := strings.TrimSpace(os.Getenv("ORCH_LIVE_SMOKE_TIMEOUT_SECONDS")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 10 || parsed > 600 {
			t.Fatalf("live smoke refused: ORCH_LIVE_SMOKE_TIMEOUT_SECONDS=%q must be an integer in [10,600]", raw)
		}
		timeoutSeconds = parsed
	}
	var keys []string
	seen := map[string]bool{}
	for _, key := range strings.Split(os.Getenv("ORCH_LIVE_SMOKE_ENV_KEYS"), ",") {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		if !liveEnvKeyPattern.MatchString(key) {
			t.Fatalf("live smoke refused: invalid environment key name %q", key)
		}
		if seen[key] {
			t.Fatalf("live smoke refused: duplicate environment key %q", key)
		}
		if _, ok := os.LookupEnv(key); !ok {
			t.Fatalf("live smoke refused: environment variable %s is not set", key)
		}
		seen[key] = true
		keys = append(keys, key)
	}
	return LiveConfig{
		Adapter:       adapter,
		Timeout:       time.Duration(timeoutSeconds) * time.Second,
		BudgetUSD:     budget,
		IsolationPath: os.Getenv("ORCH_LIVE_SMOKE_ISOLATION"),
		EnvKeys:       keys,
	}
}

// LaunchEnv returns the explicit allowlisted credential/config environment
// entries for the adapter launch. Values are never logged by this package.
func (c LiveConfig) LaunchEnv(t *testing.T) []string {
	t.Helper()
	env := make([]string, 0, len(c.EnvKeys))
	for _, key := range c.EnvKeys {
		value, ok := os.LookupEnv(key)
		if !ok {
			t.Fatalf("live smoke refused: environment variable %s is not set", key)
		}
		env = append(env, key+"="+value)
	}
	return env
}

// RunLiveSmoke probes, launches one bounded live turn and records normalized
// lifecycle behavior and reported cost. With ORCH_LIVE_SMOKE_RESUME=1 it also
// attempts one resumed turn using the recorded native session ID. Payload
// content is left under the adapter's default digest policy.
func RunLiveSmoke(t *testing.T, cfg LiveConfig, h host.Host) {
	t.Helper()
	if os.Getenv("ORCH_LIVE_SMOKE") != "1" || os.Getenv("ORCH_LIVE_SMOKE_CONFIRM") != "YES" {
		t.Fatal("live smoke refused: explicit opt-in environment is missing")
	}
	if cfg.Timeout <= 0 || cfg.BudgetUSD <= 0 || cfg.BudgetUSD > liveMaxBudgetUSD {
		t.Fatal("live smoke refused: invalid live configuration")
	}
	isolation := cfg.IsolationPath
	if isolation == "" {
		isolation = "(default bubblewrap from PATH)"
	}
	t.Logf("live-smoke: adapter=%s started_utc=%s os=%s/%s go=%s budget_usd=%.2f timeout=%s isolation=%q env_keys=%v resume_requested=%t",
		cfg.Adapter, time.Now().UTC().Format(time.RFC3339), runtime.GOOS, runtime.GOARCH, runtime.Version(),
		cfg.BudgetUSD, cfg.Timeout, isolation, cfg.EnvKeys, os.Getenv("ORCH_LIVE_SMOKE_RESUME") == "1")

	caps := h.Probe()
	t.Logf("live-smoke: probe host=%s version=%q launch=%s resume=%s stop=%s event_stream=%s",
		caps.Host, caps.Version, caps.Launch, caps.Resume, caps.Stop, caps.EventStream)
	if caps.Version == "" || (caps.Launch != host.Advisory && caps.Launch != host.Enforced) {
		t.Fatalf("live smoke refused: probe does not report a launchable host (isolation boundary unavailable?)")
	}
	workspace := t.TempDir()
	started := time.Now().UTC()
	runID := fmt.Sprintf("live-smoke-%s-%d", cfg.Adapter, started.UnixNano())
	first := collectLiveRun(t, h, cfg, "launch", func() (host.RunHandle, <-chan host.Event, error) {
		return h.Start(host.LaunchSpec{
			RunID:        runID,
			Attempt:      1,
			MissionID:    liveMissionID,
			AssignmentID: liveAssignmentID,
			Workspace:    workspace,
			Prompt:       livePrompt,
			Deadline:     time.Now().Add(cfg.Timeout),
		})
	})
	reportedCost := 0.0
	anyCost := first.costReported
	if first.costReported {
		reportedCost += first.costUSD
	}

	if os.Getenv("ORCH_LIVE_SMOKE_RESUME") == "1" {
		if caps.Resume == host.Unsupported {
			t.Fatalf("live smoke resume requested but probe reports resume unsupported")
		}
		sessionID := first.sessionID
		if sessionID == "" {
			t.Fatal("live smoke resume requested but no native session id was observed")
		}
		resumeID := fmt.Sprintf("live-smoke-%s-resume-%d", cfg.Adapter, time.Now().UTC().UnixNano())
		second := collectLiveRun(t, h, cfg, "resume", func() (host.RunHandle, <-chan host.Event, error) {
			return h.Resume(host.ResumeSpec{
				RunID:           resumeID,
				Attempt:         2,
				MissionID:       liveMissionID,
				AssignmentID:    liveAssignmentID,
				Workspace:       workspace,
				Prompt:          liveResumePrompt,
				NativeSessionID: sessionID,
				Deadline:        time.Now().Add(cfg.Timeout),
			})
		})
		if second.handle.NativeSessionID != "" && second.handle.NativeSessionID != sessionID {
			t.Errorf("live-smoke: resume handle native session id = %q, want %q", second.handle.NativeSessionID, sessionID)
		}
		if second.costReported {
			reportedCost += second.costUSD
			anyCost = true
		}
	}
	if anyCost {
		t.Logf("live-smoke: reported total cost %.4f USD (authorized budget %.2f USD)", reportedCost, cfg.BudgetUSD)
		if reportedCost > cfg.BudgetUSD {
			t.Errorf("live-smoke: reported cost %.4f USD exceeds authorized budget %.2f USD", reportedCost, cfg.BudgetUSD)
		}
	} else {
		t.Logf("live-smoke: reported cost unavailable (provider did not report USD cost; authorized budget %.2f USD)", cfg.BudgetUSD)
	}
	if !t.Failed() {
		t.Logf("live-smoke: RESULT=PASS adapter=%s finished_utc=%s", cfg.Adapter, time.Now().UTC().Format(time.RFC3339))
	}
}

type liveRunResult struct {
	handle       host.RunHandle
	events       []host.Event
	sessionID    string
	costUSD      float64
	costReported bool
}

func collectLiveRun(t *testing.T, h host.Host, cfg LiveConfig, label string, start func() (host.RunHandle, <-chan host.Event, error)) liveRunResult {
	t.Helper()
	begin := time.Now()
	handle, stream, err := start()
	if err != nil {
		t.Fatalf("live-smoke: %s start failed: %v", label, err)
	}
	if stream == nil {
		t.Fatalf("live-smoke: %s returned a nil event stream", label)
	}
	defer func() {
		if stopErr := h.Stop(handle); stopErr != nil {
			t.Errorf("live-smoke: %s Stop returned %v", label, stopErr)
		}
	}()

	var events []host.Event
	safety := time.NewTimer(cfg.Timeout + liveSafetySlack)
	defer safety.Stop()
readLoop:
	for {
		select {
		case ev, ok := <-stream:
			if !ok {
				break readLoop
			}
			events = append(events, ev)
		case <-safety.C:
			t.Fatalf("live-smoke: %s event stream did not close within %s", label, cfg.Timeout+liveSafetySlack)
		}
	}
	elapsed := time.Since(begin)
	if len(events) < 2 {
		t.Fatalf("live-smoke: %s delivered %d events, want at least run.started and run.terminated", label, len(events))
	}
	if events[0].Type != host.EventRunStarted {
		t.Errorf("live-smoke: %s first event = %q, want %q", label, events[0].Type, host.EventRunStarted)
	}
	terminalCount := 0
	types := map[string]int{}
	var prevSeq int64
	var terminal host.Event
	for i, ev := range events {
		if ev.Sequence <= prevSeq && i > 0 {
			t.Errorf("live-smoke: %s event %d sequence %d not increasing after %d", label, i, ev.Sequence, prevSeq)
		}
		prevSeq = ev.Sequence
		types[ev.Type]++
		if ev.Type == host.EventRunTerminated {
			terminalCount++
			terminal = ev
		}
		if ev.RunID != handle.RunID || ev.Attempt != handle.Attempt {
			t.Errorf("live-smoke: %s event %d identity run=%q attempt=%d, want run=%q attempt=%d", label, i, ev.RunID, ev.Attempt, handle.RunID, handle.Attempt)
		}
	}
	if terminalCount != 1 || terminal.Type != host.EventRunTerminated || terminal.Sequence != events[len(events)-1].Sequence {
		t.Errorf("live-smoke: %s terminal events = %d, last = %q, want exactly one final run.terminated", label, terminalCount, events[len(events)-1].Type)
	}
	sortedTypes := make([]string, 0, len(types))
	for typ := range types {
		sortedTypes = append(sortedTypes, typ)
	}
	sort.Strings(sortedTypes)
	parts := make([]string, 0, len(sortedTypes))
	for _, typ := range sortedTypes {
		parts = append(parts, fmt.Sprintf("%s=%d", typ, types[typ]))
	}
	t.Logf("live-smoke: %s handle run_id=%s attempt=%d host=%s native_session_id=%q pid=%d process_identity=%q duration=%s",
		label, handle.RunID, handle.Attempt, handle.Host, handle.NativeSessionID, handle.PID, handle.ProcessIdentity, elapsed.Round(time.Millisecond))
	t.Logf("live-smoke: %s events total=%d %s", label, len(events), strings.Join(parts, " "))

	result := liveRunResult{handle: handle, events: events}
	for _, ev := range events {
		if ev.Type == "session.started" {
			if id, ok := ev.Payload["session_id"].(string); ok && id != "" && result.sessionID == "" {
				result.sessionID = id
			}
		}
		if ev.Type == "run.result" {
			if cost, ok := liveNumber(ev.Payload["total_cost_usd"]); ok {
				result.costUSD = cost
				result.costReported = true
			}
			if usage, ok := ev.Payload["usage"]; ok {
				if encoded, err := json.Marshal(usage); err == nil {
					t.Logf("live-smoke: %s usage=%s", label, encoded)
				}
			}
		}
	}
	if id, ok := terminal.Payload["session_id"].(string); ok && id != "" {
		result.sessionID = id
	}
	if result.sessionID == "" {
		result.sessionID = handle.NativeSessionID
	}
	t.Logf("live-smoke: %s terminal outcome=%v result=%v exit_code=%v signal=%v cancelled=%v timed_out=%v session_id=%v events_dropped=%v spool_failed=%v",
		label,
		terminal.Payload["outcome"], terminal.Payload["result"], terminal.Payload["exit_code"], terminal.Payload["signal"],
		terminal.Payload["cancelled"], terminal.Payload["timed_out"], terminal.Payload["session_id"],
		terminal.Payload["events_dropped"], terminal.Payload["spool_failed"])
	if outcome, _ := terminal.Payload["outcome"].(string); !host.ValidOutcome(outcome) {
		t.Errorf("live-smoke: %s terminal outcome = %q, want a canonical outcome", label, outcome)
	}
	if outcome, _ := terminal.Payload["outcome"].(string); outcome != host.OutcomeExited {
		t.Errorf("live-smoke: %s terminal outcome = %q, want %q", label, outcome, host.OutcomeExited)
	}
	if resultState, _ := terminal.Payload["result"].(string); resultState != "success" {
		t.Errorf("live-smoke: %s terminal result = %q, want \"success\"", label, resultState)
	}
	if result.costReported {
		t.Logf("live-smoke: %s reported cost_usd=%.4f", label, result.costUSD)
	} else {
		t.Logf("live-smoke: %s reported cost_usd=unavailable", label)
	}
	return result
}

func liveNumber(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		return v, true
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case json.Number:
		n, err := v.Float64()
		return n, err == nil
	}
	return 0, false
}
