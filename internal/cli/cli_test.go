package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func run(t *testing.T, args ...string) (int, Envelope, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	app := newTestApp(&stdout, &stderr)
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	app.Root = root
	code := app.Run(args)
	var env Envelope
	jsonOut := false
	for _, arg := range args {
		if arg == "--json" {
			jsonOut = true
			break
		}
	}
	if jsonOut && stdout.Len() > 0 {
		if err := json.Unmarshal(stdout.Bytes(), &env); err != nil {
			t.Fatalf("stdout is not one JSON envelope: %v\n%s", err, stdout.String())
		}
	}
	return code, env, stderr.String()
}

func TestVersionJSON(t *testing.T) {
	code, env, _ := run(t, "--json", "version")
	if code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	if !env.OK || env.SchemaVersion != "1" {
		t.Fatalf("envelope = %+v", env)
	}
	result, ok := env.Result.(map[string]any)
	if !ok {
		t.Fatalf("result type = %T", env.Result)
	}
	if result["version"] != Version {
		t.Fatalf("version = %v", result["version"])
	}
}

func TestUnknownCommandIsUsage(t *testing.T) {
	code, env, _ := run(t, "--json", "nope")
	if code != ExitUsage {
		t.Fatalf("exit = %d, want %d", code, ExitUsage)
	}
	if env.OK || env.Error == nil || env.Error.Kind != "usage" {
		t.Fatalf("envelope = %+v", env)
	}
}

func TestDoctorChecksSchemas(t *testing.T) {
	code, env, _ := run(t, "--json", "doctor")
	if code != ExitOK || !env.OK {
		t.Fatalf("exit = %d, envelope = %+v", code, env)
	}
	result := env.Result.(map[string]any)
	checks := result["checks"].([]any)
	if len(checks) < 5 {
		t.Fatalf("got %d checks, want at least 5", len(checks))
	}
	for _, raw := range checks {
		c := raw.(map[string]any)
		if c["ok"] != true {
			t.Errorf("check %v failed: %v", c["name"], c["detail"])
		}
	}
}

func TestHostListReportsFakeHonestly(t *testing.T) {
	code, env, _ := run(t, "--json", "host", "list")
	if code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	list := env.Result.([]any)
	if len(list) != 3 {
		t.Fatalf("got %d hosts, want fake, claude-code and codex", len(list))
	}
	caps := list[0].(map[string]any)
	if caps["host"] != "fake" || caps["resume"] != "unsupported" {
		t.Fatalf("fake capabilities = %+v", caps)
	}
	claudeCaps := list[1].(map[string]any)
	if claudeCaps["host"] != "claude-code" || claudeCaps["resume"] != "advisory" {
		t.Fatalf("claude capabilities = %+v", claudeCaps)
	}
	if claudeCaps["version"] != "test-stub" || claudeCaps["launch"] != "advisory" || claudeCaps["stop"] != "enforced" || claudeCaps["event_stream"] != "advisory" {
		t.Fatalf("claude capabilities = %+v", claudeCaps)
	}
	codexCaps := list[2].(map[string]any)
	if codexCaps["host"] != "codex" || codexCaps["version"] != "codex-stub" || codexCaps["resume"] != "advisory" || codexCaps["launch"] != "advisory" || codexCaps["stop"] != "enforced" || codexCaps["event_stream"] != "advisory" {
		t.Fatalf("codex capabilities = %+v", codexCaps)
	}
}

func TestHostProbeAdapterSelection(t *testing.T) {
	code, env, _ := run(t, "--json", "host", "probe", "--adapter", "claude")
	if code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	caps := env.Result.(map[string]any)
	if caps["host"] != "claude-code" || caps["resume"] != "advisory" {
		t.Fatalf("capabilities = %+v", caps)
	}
	code, env, _ = run(t, "--json", "host", "probe", "--adapter", "codex")
	if code != ExitOK {
		t.Fatalf("codex probe exit = %d", code)
	}
	caps = env.Result.(map[string]any)
	if caps["host"] != "codex" || caps["resume"] != "advisory" {
		t.Fatalf("codex capabilities = %+v", caps)
	}
	code, _, _ = run(t, "--json", "host", "probe", "--adapter", "unknown")
	if code != ExitUsage {
		t.Fatalf("unknown adapter exit = %d, want %d", code, ExitUsage)
	}
}

func TestHostProbeClaudeRequiresConfiguredAdapter(t *testing.T) {
	var stdout, stderr bytes.Buffer
	app := New(&stdout, &stderr)
	app.Claude = nil
	code := app.Run([]string{"--json", "host", "probe", "--adapter", "claude"})
	if code != ExitUnsupported {
		t.Fatalf("exit = %d, want %d; stdout=%s", code, ExitUnsupported, stdout.String())
	}
	stdout.Reset()
	app = New(&stdout, &stderr)
	app.Codex = nil
	code = app.Run([]string{"--json", "host", "probe", "--adapter", "codex"})
	if code != ExitUnsupported {
		t.Fatalf("codex exit = %d, want %d; stdout=%s", code, ExitUnsupported, stdout.String())
	}
}

func TestSimulateSuccess(t *testing.T) {
	code, env, _ := run(t, "--json", "host", "simulate",
		"--mission", "M-001", "--assignment", "A-001", "--workspace", "ws-001")
	if code != ExitOK || !env.OK {
		t.Fatalf("exit = %d, envelope = %+v", code, env)
	}
	result := env.Result.(map[string]any)
	events := result["events"].([]any)
	if len(events) != 3 {
		t.Fatalf("got %d events", len(events))
	}
	out := result["outcome"].(map[string]any)
	if out["status"] != "exited" || out["exit_code"] != float64(0) {
		t.Fatalf("outcome = %+v", out)
	}
}

func TestSimulateFailureIsCommandSuccess(t *testing.T) {
	code, env, _ := run(t, "--json", "host", "simulate", "--mission", "M-001",
		"--assignment", "A-001", "--scenario", "failure")
	if code != ExitOK {
		t.Fatalf("exit = %d, want %d: simulation completed", code, ExitOK)
	}
	out := env.Result.(map[string]any)["outcome"].(map[string]any)
	if out["status"] != "failed" || out["exit_code"] != float64(1) {
		t.Fatalf("outcome = %+v", out)
	}
}

func TestSimulateExceptionalOutcomes(t *testing.T) {
	for scenario, want := range map[string]string{
		"crash":   "crashed",
		"timeout": "timeout",
	} {
		code, env, _ := run(t, "--json", "host", "simulate", "--mission", "M-001",
			"--assignment", "A-001", "--scenario", scenario)
		if code != ExitOK {
			t.Fatalf("%s: exit = %d", scenario, code)
		}
		out := env.Result.(map[string]any)["outcome"].(map[string]any)
		if out["status"] != want {
			t.Fatalf("%s: outcome = %+v", scenario, out)
		}
	}
}

func TestSimulateRejectsBadInput(t *testing.T) {
	for name, args := range map[string][]string{
		"unknown scenario": {"host", "simulate", "--mission", "M-001", "--assignment", "A-001", "--scenario", "party"},
		"missing mission":  {"host", "simulate", "--assignment", "A-001"},
		"missing value":    {"host", "simulate", "--scenario"},
	} {
		code, env, _ := run(t, append([]string{"--json"}, args...)...)
		if code != ExitUsage {
			t.Errorf("%s: exit = %d, want %d", name, code, ExitUsage)
		}
		if env.Error == nil {
			t.Errorf("%s: missing error", name)
		}
	}
}

func TestHumanOutputHasNoJSON(t *testing.T) {
	code, _, stderr := run(t, "version")
	if code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	if stderr != "" {
		t.Fatalf("stderr = %q", stderr)
	}
}

func TestUnexpectedTrailingArgumentsAreUsage(t *testing.T) {
	for name, args := range map[string][]string{
		"version --json":        {"version", "--json"},
		"version extra":         {"version", "extra"},
		"doctor extra":          {"doctor", "extra"},
		"host list extra":       {"host", "list", "extra"},
		"host probe extra":      {"host", "probe", "extra"},
		"simulate stray arg":    {"host", "simulate", "--mission", "M-001", "--assignment", "A-001", "extra"},
		"simulate unknown flag": {"host", "simulate", "--mission", "M-001", "--assignment", "A-001", "--nope"},
		"simulate empty argv":   {"host", "simulate", "--mission", "M-001", "--assignment", "A-001", "--"},
	} {
		code, env, _ := run(t, append([]string{"--json"}, args...)...)
		if code != ExitUsage {
			t.Errorf("%s: exit = %d, want %d", name, code, ExitUsage)
		}
		if env.Error == nil || env.Error.Kind != "usage" {
			t.Errorf("%s: error = %+v", name, env.Error)
		}
	}
}

func TestSimulateRecordsArgvAfterSeparator(t *testing.T) {
	code, env, _ := run(t, "--json", "host", "simulate", "--mission", "M-001",
		"--assignment", "A-001", "--scenario=success", "--", "custom-agent", "--flag")
	if code != ExitOK || !env.OK {
		t.Fatalf("exit = %d, envelope = %+v", code, env)
	}
	events := env.Result.(map[string]any)["events"].([]any)
	started := events[0].(map[string]any)["payload"].(map[string]any)
	argv := started["argv"].([]any)
	if len(argv) != 2 || argv[0] != "custom-agent" || argv[1] != "--flag" {
		t.Fatalf("argv = %+v", argv)
	}
}

func TestUsageErrorsDoNotCreateDatabase(t *testing.T) {
	cases := map[string][]string{
		"no mission subcommand":     {"mission"},
		"unknown subcommand":        {"mission", "nope"},
		"show missing id":           {"mission", "show"},
		"create missing goal":       {"mission", "create", "--id", "M-1", "--criterion", "C-1:x"},
		"create missing criteria":   {"mission", "create", "--id", "M-1", "--goal", "g"},
		"create invalid id":         {"mission", "create", "--id", "-M", "--goal", "g", "--criterion", "C-1:x"},
		"transition missing to":     {"mission", "transition", "--id", "M-1"},
		"transition bad state":      {"mission", "transition", "--id", "M-1", "--to", "Sleeping"},
		"events trailing arg":       {"mission", "events", "--id", "M-1", "extra"},
		"task missing subcommand":   {"mission", "task"},
		"task missing task":         {"mission", "task", "add", "--id", "M-1"},
		"task invalid id":           {"mission", "task", "add", "--id", "M-1", "--task", "-T"},
		"dag missing id":            {"mission", "dag"},
		"attempts missing scope":    {"mission", "attempts"},
		"run missing workspace":     {"mission", "run", "--id", "M-1", "--source", ".", "--", "true"},
		"reconcile missing attempt": {"mission", "reconcile", "--id", "M-1"},
		"reconcile trailing arg":    {"mission", "reconcile", "--id", "M-1", "--attempt", "1", "extra"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			db := filepath.Join(t.TempDir(), ".orch", "state.db")
			var stdout, stderr bytes.Buffer
			app := newTestApp(&stdout, &stderr)
			app.DBPath = db
			code := app.Run(append([]string{"--json"}, args...))
			if code != ExitUsage {
				t.Fatalf("exit = %d, want %d; stdout=%s", code, ExitUsage, stdout.String())
			}
			if _, err := os.Stat(db); !os.IsNotExist(err) {
				t.Fatalf("usage error created database: %v", err)
			}
			if _, err := os.Stat(filepath.Dir(db)); !os.IsNotExist(err) {
				t.Fatalf("usage error created state directory: %v", err)
			}
		})
	}
}
