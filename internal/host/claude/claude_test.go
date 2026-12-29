package claude_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/host"
	"github.com/Y4NN777/7codagents-orch/internal/host/claude"
	"github.com/Y4NN777/7codagents-orch/internal/host/hosttest"
)

const (
	stubPrompt        = "do the thing"
	resultSuccessLine = `{"type":"result","subtype":"success","is_error":false,"result":"done","session_id":"sess-stub-1","total_cost_usd":0,"usage":{"input_tokens":15,"output_tokens":7,"cache_read_input_tokens":2,"cache_creation_input_tokens":3,"private":"omit"}}`
)

func TestMain(m *testing.M) {
	if os.Getenv("ORCH_CLAUDE_STUB") == "1" {
		os.Exit(runStub())
	}
	os.Exit(m.Run())
}

// runStub is the deterministic stand-in for the Claude Code CLI. It is the
// test binary re-executed with ORCH_CLAUDE_STUB=1, so no real CLI, network or
// credentials are used in this suite.
func runStub() int {
	if os.Getenv("ORCH_CLAUDE_STUB_ROLE") == "child" {
		signalIgnoreTerm()
		time.Sleep(30 * time.Second)
		return 0
	}
	args := os.Args[1:]
	if len(args) == 1 && args[0] == "--version" {
		if leak := os.Getenv("ORCH_CLAUDE_STUB_PROBE_LEAK"); leak != "" {
			fmt.Println(leak)
		} else {
			fmt.Println("2.1.334 (Claude Code)")
		}
		if os.Getenv("ORCH_CLAUDE_STUB_PROBE_DESCENDANT") == "1" {
			child := exec.Command(os.Args[0], "probe-child")
			childEnv := append(os.Environ(), "ORCH_CLAUDE_STUB=1", "ORCH_CLAUDE_STUB_ROLE=child")
			child.Env = childEnv
			child.Stdout = os.Stdout
			child.Stderr = os.Stderr
			if err := child.Start(); err != nil {
				fmt.Fprintf(os.Stderr, "stub: start probe descendant: %v\n", err)
				return 2
			}
			if pidfile := os.Getenv("ORCH_CLAUDE_STUB_PROBE_PIDFILE"); pidfile != "" {
				if err := os.WriteFile(pidfile, []byte(strconv.Itoa(child.Process.Pid)), 0o600); err != nil {
					fmt.Fprintf(os.Stderr, "stub: write probe pidfile: %v\n", err)
					return 2
				}
			}
		}
		return 0
	}
	wantArgs := []string{"-p", "--output-format", "stream-json", "--verbose", "--permission-mode", "default"}
	resumeArgs := []string{"-p", "--output-format", "stream-json", "--verbose", "--permission-mode", "default", "--resume", "sess-stub-1"}
	if os.Getenv("TEST_MANAGED_ARGS") == "1" {
		wantArgs = append(wantArgs, "--model", "fixture-model", "--max-budget-usd", "0.125000001")
		resumeArgs = append(resumeArgs, "--model", "fixture-model", "--max-budget-usd", "0.125000001")
	}
	if !reflect.DeepEqual(args, wantArgs) && !(os.Getenv("ORCH_CLAUDE_STUB_ALLOW_RESUME") == "1" && reflect.DeepEqual(args, resumeArgs)) {
		fmt.Fprintf(os.Stderr, "stub: unexpected argv %q\n", args)
		return 2
	}
	scenario := os.Getenv("ORCH_CLAUDE_STUB_SCENARIO")
	if scenario == "stdin-descendant" {
		child := exec.Command(os.Args[0], "stdin-child")
		child.Env = append(os.Environ(), "ORCH_CLAUDE_STUB=1", "ORCH_CLAUDE_STUB_ROLE=child")
		child.Stdin = os.Stdin
		if err := child.Start(); err != nil {
			fmt.Fprintf(os.Stderr, "stub: start stdin child: %v\n", err)
			return 2
		}
		if pidfile := os.Getenv("ORCH_CLAUDE_STUB_PIDFILE"); pidfile != "" {
			if err := os.WriteFile(pidfile, []byte(strconv.Itoa(child.Process.Pid)), 0o600); err != nil {
				fmt.Fprintf(os.Stderr, "stub: write pidfile: %v\n", err)
				return 2
			}
		}
		fmt.Println(`{"type":"system","subtype":"init","session_id":"sess-stub-1","model":"claude-stub","cwd":"/work"}`)
		fmt.Println(resultSuccessLine)
		return 0
	}
	prompt, err := io.ReadAll(os.Stdin)
	if err != nil {
		fmt.Fprintf(os.Stderr, "stub: read prompt: %v\n", err)
		return 2
	}
	if expected := os.Getenv("ORCH_CLAUDE_STUB_EXPECT_PROMPT"); expected != "" && string(prompt) != expected {
		fmt.Fprintln(os.Stderr, "stub: prompt did not match expected stdin")
		return 2
	}
	initLine := `{"type":"system","subtype":"init","session_id":"sess-stub-1","model":"claude-stub","cwd":"/work"}`
	switch scenario {
	case "success":
		fmt.Println(initLine)
		fmt.Println(`{"type":"assistant","message":{"content":[{"type":"text","text":"hello from stub"}]}}`)
		fmt.Println(resultSuccessLine)
		return 0
	case "failure":
		fmt.Println(initLine)
		fmt.Println(`{"type":"result","subtype":"error_during_execution","is_error":true,"result":"boom","session_id":"sess-stub-1"}`)
		return 1
	case "mixed":
		fmt.Println(initLine)
		fmt.Println("not json")
		fmt.Println(`{"type":"rate_limit_event","retry_after":1}`)
		fmt.Println(`{"type":"assistant","message":{"content":[{"type":"text","text":"hello from stub"},{"type":"tool_use","id":"tool-1","name":"Read","input":{"path":"a.txt"}},{"type":"thinking","thinking":"hidden"}]}}`)
		fmt.Fprintln(os.Stderr, "diagnostic")
		fmt.Println(`{"type":"result","subtype":"success","is_error":false,"result":"ok","session_id":"sess-stub-1"}`)
		return 0
	case "interleave":
		fmt.Println(initLine)
		for i := 0; i < 300; i++ {
			fmt.Printf("{\"type\":\"assistant\",\"message\":{\"content\":[{\"type\":\"text\",\"text\":\"out-%d\"}]}}\n", i)
			fmt.Fprintf(os.Stderr, "err-%d\n", i)
		}
		fmt.Println(resultSuccessLine)
		return 0
	case "storm":
		signalIgnoreTerm()
		for i := 0; i < 500; i++ {
			fmt.Fprintf(os.Stderr, "storm-%d\n", i)
		}
		if ready := os.Getenv("ORCH_CLAUDE_STUB_READYFILE"); ready != "" {
			if err := os.WriteFile(ready, []byte("ready\n"), 0o600); err != nil {
				fmt.Fprintf(os.Stderr, "stub: write ready file: %v\n", err)
				return 2
			}
		}
		time.Sleep(30 * time.Second)
		return 0
	case "oversize":
		fmt.Println(initLine)
		fmt.Println(strings.Repeat("x", 1100*1024))
		fmt.Println(resultSuccessLine)
		return 0
	case "error-exit0":
		fmt.Println(initLine)
		fmt.Println(`{"type":"result","subtype":"success","is_error":true,"result":"bad","session_id":"sess-stub-1"}`)
		return 0
	case "missing-result":
		fmt.Println(initLine)
		return 0
	case "duplicate-result":
		fmt.Println(initLine)
		fmt.Println(resultSuccessLine)
		fmt.Println(resultSuccessLine)
		return 0
	case "big-result":
		fmt.Println(initLine)
		fmt.Printf("{\"type\":\"result\",\"subtype\":\"success\",\"is_error\":false,\"result\":%q,\"session_id\":\"sess-stub-1\"}\n", strings.Repeat("R", 6000))
		return 0
	case "spool":
		fmt.Println(initLine)
		for i := 0; i < 200; i++ {
			fmt.Printf("{\"type\":\"assistant\",\"message\":{\"content\":[{\"type\":\"text\",\"text\":\"spool-%03d\"}]}}\n", i)
		}
		fmt.Println(resultSuccessLine)
		if ready := os.Getenv("ORCH_CLAUDE_STUB_READYFILE"); ready != "" {
			if err := os.WriteFile(ready, []byte("ready\n"), 0o600); err != nil {
				return 2
			}
		}
		return 0
	case "hang":
		signalIgnoreTerm()
		fmt.Println(initLine)
		time.Sleep(30 * time.Second)
		return 0
	case "hang-child":
		child := exec.Command(os.Args[0], "child")
		child.Env = append(os.Environ(), "ORCH_CLAUDE_STUB=1", "ORCH_CLAUDE_STUB_ROLE=child")
		if err := child.Start(); err != nil {
			fmt.Fprintf(os.Stderr, "stub: start child: %v\n", err)
			return 2
		}
		if pidfile := os.Getenv("ORCH_CLAUDE_STUB_PIDFILE"); pidfile != "" {
			if err := os.WriteFile(pidfile, []byte(strconv.Itoa(child.Process.Pid)), 0o600); err != nil {
				fmt.Fprintf(os.Stderr, "stub: write pidfile: %v\n", err)
				return 2
			}
		}
		signalIgnoreTerm()
		fmt.Println(initLine)
		time.Sleep(30 * time.Second)
		return 0
	default:
		fmt.Fprintln(os.Stderr, "stub: unknown scenario")
		return 2
	}
}

func signalIgnoreTerm() {
	signal.Ignore(syscall.SIGTERM)
}

// stubIsolation writes a deterministic stand-in boundary launcher. It records
// its arguments when ORCH_BOUNDARY_LOG is set, then execs the command after
// the "--" separator. It is never a real sandbox.
func stubIsolation(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "stub-boundary")
	script := `#!/bin/sh
if [ -n "$ORCH_BOUNDARY_LOG" ]; then
  : > "$ORCH_BOUNDARY_LOG"
  for arg in "$@"; do printf '%s\n' "$arg" >> "$ORCH_BOUNDARY_LOG"; done
fi
while [ "$#" -gt 0 ] && [ "$1" != "--" ]; do shift; done
shift
[ "$#" -gt 0 ] || exit 2
exec "$@"
`
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func failingIsolation(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "failing-boundary")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func stubHost(t *testing.T, scenario string, extraEnv ...string) *claude.Host {
	t.Helper()
	env := []string{
		"ORCH_CLAUDE_STUB=1",
		"ORCH_CLAUDE_STUB_SCENARIO=" + scenario,
		"ORCH_CLAUDE_STUB_EXPECT_PROMPT=" + stubPrompt,
		"ORCH_CLAUDE_STUB_ALLOW_RESUME=1",
	}
	env = append(env, extraEnv...)
	fixed := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	return claude.New(claude.Options{
		Path:          os.Args[0],
		Env:           env,
		ProbeEnv:      []string{"ORCH_CLAUDE_STUB=1"},
		IsolationPath: stubIsolation(t),
		Grace:         100 * time.Millisecond,
		Clock:         func() time.Time { return fixed },
		// Normalization assertions inspect raw content; default-policy tests
		// build their own host without this opt-in.
		Payload: host.PayloadPolicy{Content: host.ContentRaw},
	})
}

func policyHost(t *testing.T, policy host.PayloadPolicy, delivery host.DeliveryPolicy, scenario string, extraEnv ...string) *claude.Host {
	t.Helper()
	env := []string{
		"ORCH_CLAUDE_STUB=1",
		"ORCH_CLAUDE_STUB_SCENARIO=" + scenario,
		"ORCH_CLAUDE_STUB_EXPECT_PROMPT=" + stubPrompt,
	}
	env = append(env, extraEnv...)
	return claude.New(claude.Options{
		Path:          os.Args[0],
		Env:           env,
		ProbeEnv:      []string{"ORCH_CLAUDE_STUB=1"},
		IsolationPath: stubIsolation(t),
		Grace:         100 * time.Millisecond,
		Payload:       policy,
		Delivery:      delivery,
	})
}

func stubSpec(t *testing.T) host.LaunchSpec {
	t.Helper()
	return host.LaunchSpec{
		AssignmentID: "A-001",
		MissionID:    "M-001",
		Workspace:    t.TempDir(),
		Prompt:       stubPrompt,
		Deadline:     time.Now().Add(time.Minute),
	}
}

func stubResumeSpec(t *testing.T) host.ResumeSpec {
	t.Helper()
	return host.ResumeSpec{
		MissionID:       "M-001",
		AssignmentID:    "A-001",
		Workspace:       t.TempDir(),
		Prompt:          stubPrompt,
		NativeSessionID: "sess-stub-1",
		Deadline:        time.Now().Add(time.Minute),
	}
}

func TestClaudeConformance(t *testing.T) {
	hosttest.Run(t, hosttest.Factory{
		New: func(t *testing.T) host.Host { return stubHost(t, "success") },
		ValidSpec: func(t *testing.T) host.LaunchSpec {
			return stubSpec(t)
		},
		InvalidSpec: func(t *testing.T) host.LaunchSpec {
			spec := stubSpec(t)
			spec.Prompt = "   "
			return spec
		},
		ValidResume: func(t *testing.T) host.ResumeSpec {
			spec := stubResumeSpec(t)
			spec.RunID = "resume-conformance-1"
			return spec
		},
		InvalidResume: func(t *testing.T) host.ResumeSpec {
			spec := stubResumeSpec(t)
			spec.NativeSessionID = ""
			return spec
		},
	})
}

func TestProbeStubAndMissingBinary(t *testing.T) {
	caps := stubHost(t, "success").Probe()
	if caps.Host != claude.HostName || caps.Version != "2.1.334 (Claude Code)" {
		t.Fatalf("probe = %+v", caps)
	}
	if caps.Launch != host.Advisory || caps.EventStream != host.Advisory || caps.Stop != host.Enforced {
		t.Fatalf("probe = %+v", caps)
	}
	if caps.Resume != host.Advisory {
		t.Fatalf("resume = %q, want advisory", caps.Resume)
	}

	missing := claude.New(claude.Options{Path: filepath.Join(t.TempDir(), "no-such-claude")}).Probe()
	if missing.Version != "" || missing.Launch != host.Unsupported || missing.Stop != host.Unsupported || missing.EventStream != host.Unsupported || missing.Detail == "" {
		t.Fatalf("missing binary probe = %+v", missing)
	}
}

func TestUnsafePermissionModeIsRefused(t *testing.T) {
	h := claude.New(claude.Options{
		Path:           os.Args[0],
		Env:            []string{"ORCH_CLAUDE_STUB=1", "ORCH_CLAUDE_STUB_SCENARIO=success"},
		PermissionMode: "bypassPermissions",
	})
	if caps := h.Probe(); caps.Launch != host.Unsupported || caps.Version != "" {
		t.Fatalf("probe with bypassPermissions = %+v", caps)
	}
	handle, stream, err := h.Start(stubSpec(t))
	if !errors.Is(err, host.ErrInvalidSpec) {
		t.Fatalf("Start error = %v, want ErrInvalidSpec", err)
	}
	if handle != (host.RunHandle{}) || stream != nil {
		t.Fatalf("Start returned handle=%+v stream=%v", handle, stream)
	}
}

func TestStartRejectsInvalidSpecs(t *testing.T) {
	h := stubHost(t, "success")
	cases := map[string]func(*host.LaunchSpec){
		"missing mission":    func(s *host.LaunchSpec) { s.MissionID = "" },
		"missing assignment": func(s *host.LaunchSpec) { s.AssignmentID = "" },
		"missing prompt":     func(s *host.LaunchSpec) { s.Prompt = "" },
		"argv supplied":      func(s *host.LaunchSpec) { s.Argv = []string{"sh", "-c", "true"} },
		"scenario supplied":  func(s *host.LaunchSpec) { s.Scenario = "success" },
		"missing workspace":  func(s *host.LaunchSpec) { s.Workspace = "" },
		"missing deadline":   func(s *host.LaunchSpec) { s.Deadline = time.Time{} },
		"past deadline":      func(s *host.LaunchSpec) { s.Deadline = time.Now().Add(-time.Second) },
	}
	file := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases["file workspace"] = func(s *host.LaunchSpec) { s.Workspace = file }

	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			spec := stubSpec(t)
			mutate(&spec)
			handle, stream, err := h.Start(spec)
			if !errors.Is(err, host.ErrInvalidSpec) {
				t.Fatalf("error = %v, want ErrInvalidSpec", err)
			}
			if handle != (host.RunHandle{}) || stream != nil {
				t.Fatalf("handle=%+v stream=%v", handle, stream)
			}
		})
	}
}

func TestResumeStreamsAndValidatesIdentity(t *testing.T) {
	h := stubHost(t, "success")
	spec := stubResumeSpec(t)
	spec.RunID = "M-001-run-2"
	spec.Attempt = 2
	handle, stream, err := h.Resume(spec)
	if err != nil {
		t.Fatal(err)
	}
	if handle.RunID != "M-001-run-2" || handle.Attempt != 2 || handle.Host != claude.HostName ||
		handle.NativeSessionID != "sess-stub-1" || handle.PID <= 0 || handle.ProcessIdentity == "" {
		t.Fatalf("handle = %+v", handle)
	}
	events := hosttest.Collect(t, stream)
	if len(events) == 0 || events[0].Type != host.EventRunStarted ||
		events[0].Payload["resumed_from_session_id"] != "sess-stub-1" {
		t.Fatalf("started event = %+v", events)
	}
	if last := events[len(events)-1]; last.Type != host.EventRunTerminated ||
		last.Payload["outcome"] != host.OutcomeExited || last.Payload["result"] != "success" ||
		last.Payload["session_id"] != "sess-stub-1" {
		t.Fatalf("terminal event = %+v", last)
	}
	if err := h.Stop(handle); err != nil {
		t.Fatalf("Stop resumed run: %v", err)
	}
}

func TestResumeFailureAndSpecRefusals(t *testing.T) {
	h := stubHost(t, "failure")
	spec := stubResumeSpec(t)
	spec.RunID = "resume-fail-1"
	spec.Deadline = time.Now().Add(time.Minute)
	_, stream, err := h.Resume(spec)
	if err != nil {
		t.Fatal(err)
	}
	events := hosttest.Collect(t, stream)
	last := events[len(events)-1]
	if last.Type != host.EventRunTerminated || last.Payload["outcome"] != host.OutcomeFailed ||
		last.Payload["exit_code"] != 1 || last.Payload["result"] != "error" {
		t.Fatalf("failed resume terminal = %+v", last)
	}

	valid := stubHost(t, "success")
	cases := map[string]func(*host.ResumeSpec){
		"missing run_id":     func(s *host.ResumeSpec) { s.RunID = "" },
		"missing mission":    func(s *host.ResumeSpec) { s.MissionID = "" },
		"missing assignment": func(s *host.ResumeSpec) { s.AssignmentID = "" },
		"missing workspace":  func(s *host.ResumeSpec) { s.Workspace = "" },
		"missing prompt":     func(s *host.ResumeSpec) { s.Prompt = "  " },
		"missing session":    func(s *host.ResumeSpec) { s.NativeSessionID = "" },
		"session newline":    func(s *host.ResumeSpec) { s.NativeSessionID = "sess\n1" },
		"missing deadline":   func(s *host.ResumeSpec) { s.Deadline = time.Time{} },
		"past deadline":      func(s *host.ResumeSpec) { s.Deadline = time.Now().Add(-time.Second) },
		"negative attempt":   func(s *host.ResumeSpec) { s.Attempt = -1 },
		"file workspace":     func(s *host.ResumeSpec) { s.Workspace = filepath.Join(t.TempDir(), "file") },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			candidate := stubResumeSpec(t)
			if name == "file workspace" {
				path := filepath.Join(t.TempDir(), "file")
				if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
					t.Fatal(err)
				}
				candidate.Workspace = path
				mutate(&candidate)
			} else {
				mutate(&candidate)
			}
			handle, stream, err := valid.Resume(candidate)
			if !errors.Is(err, host.ErrInvalidSpec) || handle != (host.RunHandle{}) || stream != nil {
				t.Fatalf("Resume = handle %+v stream %v err %v", handle, stream, err)
			}
		})
	}

	unavailable := claude.New(claude.Options{
		Path:          os.Args[0],
		Env:           []string{"ORCH_CLAUDE_STUB=1", "ORCH_CLAUDE_STUB_SCENARIO=success", "ORCH_CLAUDE_STUB_ALLOW_RESUME=1"},
		ProbeEnv:      []string{"ORCH_CLAUDE_STUB=1"},
		IsolationPath: filepath.Join(t.TempDir(), "missing-boundary"),
	})
	unavailableSpec := stubResumeSpec(t)
	unavailableSpec.RunID = "resume-no-boundary-1"
	if handle, stream, err := unavailable.Resume(unavailableSpec); !errors.Is(err, host.ErrIsolationUnavailable) || handle != (host.RunHandle{}) || stream != nil {
		t.Fatalf("Resume without boundary = handle %+v stream %v err %v", handle, stream, err)
	}
}

func TestIsolationBoundaryIsRequiredAndFailsClosed(t *testing.T) {
	for name, boundary := range map[string]string{
		"missing": filepath.Join(t.TempDir(), "no-such-boundary"),
		"failing": failingIsolation(t),
	} {
		t.Run(name, func(t *testing.T) {
			h := claude.New(claude.Options{
				Path:          os.Args[0],
				Env:           []string{"ORCH_CLAUDE_STUB=1", "ORCH_CLAUDE_STUB_SCENARIO=success"},
				ProbeEnv:      []string{"ORCH_CLAUDE_STUB=1"},
				IsolationPath: boundary,
				Grace:         100 * time.Millisecond,
			})
			caps := h.Probe()
			if caps.Version != "2.1.334 (Claude Code)" || caps.Launch != host.Unsupported ||
				caps.EventStream != host.Unsupported || caps.Stop != host.Unsupported || caps.Resume != host.Unsupported ||
				!strings.Contains(caps.Detail, "isolation boundary unavailable") {
				t.Fatalf("probe with unavailable boundary = %+v", caps)
			}
			handle, stream, err := h.Start(stubSpec(t))
			if !errors.Is(err, host.ErrIsolationUnavailable) {
				t.Fatalf("Start error = %v, want ErrIsolationUnavailable", err)
			}
			if handle != (host.RunHandle{}) || stream != nil {
				t.Fatalf("Start returned handle=%+v stream=%v", handle, stream)
			}
		})
	}
}

func TestIsolationBoundaryWrapsLaunchAndWorkspace(t *testing.T) {
	log := filepath.Join(t.TempDir(), "boundary.args")
	h := stubHost(t, "success", "ORCH_BOUNDARY_LOG="+log)
	spec := stubSpec(t)
	handle, stream, err := h.Start(spec)
	if err != nil {
		t.Fatal(err)
	}
	events := hosttest.Collect(t, stream)
	if last := events[len(events)-1]; last.Type != host.EventRunTerminated || last.Payload["outcome"] != host.OutcomeExited {
		t.Fatalf("last event = %+v", last)
	}
	workspace, err := filepath.Abs(spec.Workspace)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	gotArgs := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	wantArgs := []string{
		"--die-with-parent", "--unshare-pid", "--unshare-ipc", "--unshare-uts", "--ro-bind", "/", "/",
		"--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp",
		"--bind", workspace, workspace, "--chdir", workspace, "--",
		os.Args[0], "-p", "--output-format", "stream-json", "--verbose", "--permission-mode", "default",
	}
	if !reflect.DeepEqual(gotArgs, wantArgs) {
		t.Fatalf("boundary argv = %q, want %q", gotArgs, wantArgs)
	}
	if handle.PID <= 0 || handle.ProcessIdentity == "" || !strings.Contains(handle.ProcessIdentity, ":") {
		t.Fatalf("handle process identity = %+v", handle)
	}
	if started := events[0]; started.Payload["pid"] != handle.PID || started.Payload["process_identity"] != handle.ProcessIdentity {
		t.Fatalf("run.started identity = %+v", started)
	}
}

func TestStdinWriterUnblockedWhenDescendantHoldsPipe(t *testing.T) {
	pidfile := filepath.Join(t.TempDir(), "stdin-child.pid")
	h := stubHost(t, "stdin-descendant", "ORCH_CLAUDE_STUB_PIDFILE="+pidfile)
	spec := stubSpec(t)
	// Larger than the pipe buffer so the stdin writer blocks while the child
	// that inherited the read end keeps it open after its parent exits.
	spec.Prompt = strings.Repeat("p", 512*1024)
	start := time.Now()
	handle, stream, err := h.Start(spec)
	if err != nil {
		t.Fatal(err)
	}
	events := hosttest.Collect(t, stream)
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("run with stdin-holding descendant took %v", elapsed)
	}
	if len(events) == 0 {
		t.Fatal("no events")
	}
	last := events[len(events)-1]
	if last.Type != host.EventRunTerminated || last.Payload["outcome"] != host.OutcomeExited {
		t.Fatalf("last event = %+v", last)
	}
	if err := h.Stop(handle); err != nil {
		t.Fatalf("Stop completed run error = %v", err)
	}
	data, err := os.ReadFile(pidfile)
	if err != nil {
		t.Fatalf("read descendant pidfile: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for processAliveOrZombie(pid) {
		if time.Now().After(deadline) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("descendant %d survived run cleanup", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestSuccessStreamNormalization(t *testing.T) {
	h := stubHost(t, "success")
	spec := stubSpec(t)
	handle, stream, err := h.Start(spec)
	if err != nil {
		t.Fatal(err)
	}
	events := hosttest.Collect(t, stream)
	wantTypes := []string{host.EventRunStarted, "session.started", host.EventRunOutput, "run.result", host.EventRunTerminated}
	if len(events) != len(wantTypes) {
		t.Fatalf("got %d events, want %d: %+v", len(events), len(wantTypes), events)
	}
	for i, want := range wantTypes {
		if events[i].Type != want {
			t.Errorf("event %d type = %q, want %q", i, events[i].Type, want)
		}
	}
	if events[1].Payload["session_id"] != "sess-stub-1" || events[1].Payload["model"] != "claude-stub" {
		t.Errorf("session.started payload = %v", events[1].Payload)
	}
	if events[2].Payload["stream"] != "assistant" || events[2].Payload["text"] != "hello from stub" {
		t.Errorf("run.output payload = %v", events[2].Payload)
	}
	if events[3].Payload["text"] != "done" || events[3].Payload["is_error"] != false {
		t.Errorf("run.result payload = %v", events[3].Payload)
	}
	usage, _ := json.Marshal(events[3].Payload["usage"])
	if string(usage) != `{"cache_creation_input_tokens":3,"cache_read_input_tokens":2,"input_tokens":15,"output_tokens":7}` {
		t.Errorf("unexpected counters %s", usage)
	}
	term := events[4].Payload
	if term["outcome"] != "exited" || term["exit_code"] != 0 || term["cancelled"] != false || term["timed_out"] != false || term["session_id"] != "sess-stub-1" {
		t.Errorf("run.terminated payload = %v", term)
	}
	if err := h.Stop(handle); err != nil {
		t.Fatalf("Stop after completion: %v", err)
	}
}

func TestFailureExitIsRecorded(t *testing.T) {
	h := stubHost(t, "failure")
	_, stream, err := h.Start(stubSpec(t))
	if err != nil {
		t.Fatal(err)
	}
	events := hosttest.Collect(t, stream)
	last := events[len(events)-1]
	if last.Type != host.EventRunTerminated {
		t.Fatalf("last event = %q", last.Type)
	}
	if last.Payload["outcome"] != "failed" || last.Payload["exit_code"] != 1 {
		t.Fatalf("terminated payload = %v", last.Payload)
	}
	found := false
	for _, event := range events {
		if event.Type == "run.result" {
			found = true
			if event.Payload["is_error"] != true || event.Payload["text"] != "boom" {
				t.Errorf("run.result payload = %v", event.Payload)
			}
		}
	}
	if !found {
		t.Fatal("missing run.result event")
	}
}

func TestMalformedAndUnknownRecordsArePreserved(t *testing.T) {
	h := stubHost(t, "mixed")
	_, stream, err := h.Start(stubSpec(t))
	if err != nil {
		t.Fatal(err)
	}
	events := hosttest.Collect(t, stream)
	var (
		invalid, rateLimit, toolUse, stderr, result bool
	)
	for _, event := range events {
		switch event.Type {
		case host.EventHostOpaque:
			switch event.Payload["native_type"] {
			case "__invalid_json__":
				invalid = true
				if event.Payload["line"] != "not json" {
					t.Errorf("invalid line payload = %v", event.Payload)
				}
			case "rate_limit_event":
				rateLimit = true
				raw, ok := event.Payload["raw"].(json.RawMessage)
				if !ok || !strings.Contains(string(raw), `"retry_after":1`) {
					t.Errorf("opaque raw = %#v", event.Payload["raw"])
				}
			}
		case "run.tool_use":
			toolUse = true
			if event.Payload["name"] != "Read" || event.Payload["id"] != "tool-1" {
				t.Errorf("tool_use payload = %v", event.Payload)
			}
			input, ok := event.Payload["input"].(map[string]any)
			if !ok || input["path"] != "a.txt" {
				t.Errorf("tool_use input = %#v", event.Payload["input"])
			}
		case host.EventRunOutput:
			if event.Payload["stream"] == "stderr" && event.Payload["text"] == "diagnostic" {
				stderr = true
			}
		case "run.result":
			result = event.Payload["text"] == "ok"
		}
	}
	if !invalid || !rateLimit || !toolUse || !stderr || !result {
		t.Fatalf("missing normalized records: invalid=%v rateLimit=%v toolUse=%v stderr=%v result=%v", invalid, rateLimit, toolUse, stderr, result)
	}
	if events[len(events)-1].Type != host.EventRunTerminated {
		t.Fatalf("last event = %q", events[len(events)-1].Type)
	}
}

func TestStopEscalatesToSIGKILL(t *testing.T) {
	h := stubHost(t, "hang")
	handle, stream, err := h.Start(stubSpec(t))
	if err != nil {
		t.Fatal(err)
	}
	if event := <-stream; event.Type != host.EventRunStarted {
		t.Fatalf("first event = %q", event.Type)
	}
	select {
	case event := <-stream:
		if event.Type != "session.started" {
			t.Fatalf("second event = %q, want session.started (stub ignores SIGTERM)", event.Type)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("stub did not start")
	}
	stopped := make(chan error, 1)
	go func() { stopped <- h.Stop(handle) }()
	rest := hosttest.Collect(t, stream)
	if err := <-stopped; err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if len(rest) == 0 {
		t.Fatal("no terminal event after Stop")
	}
	last := rest[len(rest)-1]
	if last.Type != host.EventRunTerminated {
		t.Fatalf("last event = %q", last.Type)
	}
	if last.Payload["outcome"] != "cancelled" || last.Payload["cancelled"] != true || last.Payload["signal"] != int(syscall.SIGKILL) {
		t.Fatalf("terminated payload = %v", last.Payload)
	}
	if err := h.Stop(handle); err != nil {
		t.Fatalf("second Stop: %v", err)
	}
}

func TestStopKillsProcessGroupChild(t *testing.T) {
	pidfile := filepath.Join(t.TempDir(), "child.pid")
	h := stubHost(t, "hang-child", "ORCH_CLAUDE_STUB_PIDFILE="+pidfile)
	handle, stream, err := h.Start(stubSpec(t))
	if err != nil {
		t.Fatal(err)
	}
	if event := <-stream; event.Type != host.EventRunStarted {
		t.Fatalf("first event = %q", event.Type)
	}
	select {
	case event := <-stream:
		if event.Type != "session.started" {
			t.Fatalf("second event = %q", event.Type)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("stub did not start")
	}
	data, err := os.ReadFile(pidfile)
	if err != nil {
		t.Fatalf("read child pid: %v", err)
	}
	childPID, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatalf("parse child pid %q: %v", data, err)
	}
	stopped := make(chan error, 1)
	go func() { stopped <- h.Stop(handle) }()
	rest := hosttest.Collect(t, stream)
	if err := <-stopped; err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if len(rest) == 0 || rest[len(rest)-1].Type != host.EventRunTerminated {
		t.Fatalf("missing terminal event: %+v", rest)
	}
	deadline := time.Now().Add(3 * time.Second)
	for processAliveOrZombie(childPID) {
		if time.Now().After(deadline) {
			_ = syscall.Kill(childPID, syscall.SIGKILL)
			t.Fatalf("child process %d survived group stop", childPID)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestDeadlineTerminatesRun(t *testing.T) {
	h := stubHost(t, "hang")
	spec := stubSpec(t)
	spec.Deadline = time.Now().Add(250 * time.Millisecond)
	start := time.Now()
	_, stream, err := h.Start(spec)
	if err != nil {
		t.Fatal(err)
	}
	events := hosttest.Collect(t, stream)
	elapsed := time.Since(start)
	if elapsed > 5*time.Second {
		t.Fatalf("deadline took %v", elapsed)
	}
	last := events[len(events)-1]
	if last.Type != host.EventRunTerminated {
		t.Fatalf("last event = %q", last.Type)
	}
	if last.Payload["outcome"] != "timed_out" || last.Payload["timed_out"] != true {
		t.Fatalf("terminated payload = %v", last.Payload)
	}
	if signal, _ := last.Payload["signal"].(int); signal == 0 {
		t.Fatalf("timed-out run was not signaled: %v", last.Payload)
	}
}

func TestProbeDoesNotReceiveLaunchEnv(t *testing.T) {
	h := claude.New(claude.Options{
		Path:          os.Args[0],
		Env:           []string{"ORCH_CLAUDE_STUB=1", "ORCH_CLAUDE_STUB_PROBE_LEAK=topsecret"},
		ProbeEnv:      []string{"ORCH_CLAUDE_STUB=1"},
		IsolationPath: stubIsolation(t),
	})
	caps := h.Probe()
	if caps.Version != "2.1.334 (Claude Code)" {
		t.Fatalf("probe version = %q, launch credentials leaked or stub not used", caps.Version)
	}
	if caps.Launch != host.Advisory || caps.EventStream != host.Advisory {
		t.Fatalf("probe = %+v", caps)
	}
}

func TestInvalidEnvConfigurationIsRefused(t *testing.T) {
	h := claude.New(claude.Options{Path: os.Args[0], Env: []string{"NOT_AN_ENTRY"}})
	caps := h.Probe()
	if caps.Version != "" || caps.Launch != host.Unsupported || caps.Stop != host.Unsupported {
		t.Fatalf("probe with invalid env = %+v", caps)
	}
	_, stream, err := h.Start(stubSpec(t))
	if !errors.Is(err, host.ErrInvalidSpec) || stream != nil {
		t.Fatalf("Start with invalid env error = %v, stream = %v", err, stream)
	}
}

func TestProbeTimeoutIsBoundedWithPipeHoldingDescendant(t *testing.T) {
	pidfile := filepath.Join(t.TempDir(), "probe-child.pid")
	h := claude.New(claude.Options{
		Path:          os.Args[0],
		IsolationPath: stubIsolation(t),
		ProbeEnv: []string{
			"ORCH_CLAUDE_STUB=1",
			"ORCH_CLAUDE_STUB_PROBE_DESCENDANT=1",
			"ORCH_CLAUDE_STUB_PROBE_PIDFILE=" + pidfile,
		},
	})
	start := time.Now()
	caps := h.Probe()
	elapsed := time.Since(start)
	if elapsed > 3*time.Second {
		t.Fatalf("Probe took %v with a pipe-holding descendant", elapsed)
	}
	if caps.Version != "2.1.334 (Claude Code)" {
		t.Fatalf("probe = %+v", caps)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		data, err := os.ReadFile(pidfile)
		if err == nil {
			pid, convErr := strconv.Atoi(strings.TrimSpace(string(data)))
			if convErr != nil {
				t.Fatalf("parse descendant pid %q: %v", data, convErr)
			}
			for processAliveOrZombie(pid) {
				if time.Now().After(deadline) {
					_ = syscall.Kill(pid, syscall.SIGKILL)
					t.Fatalf("probe descendant %d survived probe cleanup", pid)
				}
				time.Sleep(20 * time.Millisecond)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("probe descendant pidfile was not written")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestConcurrentStreamsPreserveSequence(t *testing.T) {
	h := stubHost(t, "interleave")
	_, stream, err := h.Start(stubSpec(t))
	if err != nil {
		t.Fatal(err)
	}
	var (
		events  []host.Event
		assist  int
		stderr  int
		prevSeq int64
	)
	for event := range stream {
		if event.Sequence <= prevSeq {
			t.Fatalf("delivery out of order: sequence %d after %d", event.Sequence, prevSeq)
		}
		prevSeq = event.Sequence
		events = append(events, event)
		if event.Type == host.EventRunOutput {
			switch event.Payload["stream"] {
			case "assistant":
				assist++
			case "stderr":
				stderr++
			}
		}
		time.Sleep(100 * time.Microsecond)
	}
	if assist != 300 || stderr != 300 {
		t.Fatalf("assistant=%d stderr=%d, want 300 each; total events=%d", assist, stderr, len(events))
	}
	if len(events) == 0 || events[len(events)-1].Type != host.EventRunTerminated {
		t.Fatalf("last event = %+v", events[len(events)-1])
	}
}

func TestStopDoesNotWaitForConsumerDrain(t *testing.T) {
	ready := filepath.Join(t.TempDir(), "ready")
	h := stubHost(t, "storm", "ORCH_CLAUDE_STUB_READYFILE="+ready)
	handle, stream, err := h.Start(stubSpec(t))
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("storm stub did not finish writing")
		}
		time.Sleep(10 * time.Millisecond)
	}
	// Do not read stream before Stop: supervision must not depend on draining.
	stopped := make(chan error, 1)
	go func() { stopped <- h.Stop(handle) }()
	select {
	case err := <-stopped:
		if err != nil {
			t.Fatalf("Stop: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Stop blocked waiting for a consumer that was not draining")
	}
	events := hosttest.Collect(t, stream)
	outputs := 0
	var prevSeq int64
	for i, event := range events {
		if event.Sequence <= prevSeq {
			t.Fatalf("event %d sequence %d after %d", i, event.Sequence, prevSeq)
		}
		prevSeq = event.Sequence
		if event.Type == host.EventRunOutput && event.Payload["stream"] == "stderr" {
			outputs++
		}
	}
	if outputs != 500 {
		t.Fatalf("stderr events = %d, want 500", outputs)
	}
	last := events[len(events)-1]
	if last.Type != host.EventRunTerminated {
		t.Fatalf("last event = %q", last.Type)
	}
	if last.Payload["outcome"] != host.OutcomeCancelled || last.Payload["cancelled"] != true {
		t.Fatalf("terminated payload = %v", last.Payload)
	}
	if err := h.Stop(handle); err != nil {
		t.Fatalf("Stop after drain: %v", err)
	}
}

func TestOversizedLineDoesNotEndStream(t *testing.T) {
	h := stubHost(t, "oversize")
	_, stream, err := h.Start(stubSpec(t))
	if err != nil {
		t.Fatal(err)
	}
	events := hosttest.Collect(t, stream)
	var (
		tooLong bool
		result  bool
	)
	for _, event := range events {
		if event.Type == host.EventHostOpaque && event.Payload["native_type"] == "__line_too_long__" {
			tooLong = true
			if bytes, _ := event.Payload["bytes"].(int); bytes <= 1024*1024 {
				t.Errorf("too-long event bytes = %v", event.Payload["bytes"])
			}
		}
		if event.Type == "run.result" && event.Payload["text"] == "done" {
			result = true
		}
	}
	if !tooLong || !result {
		t.Fatalf("tooLong=%v result=%v events=%+v", tooLong, result, events)
	}
	last := events[len(events)-1]
	if last.Type != host.EventRunTerminated || last.Payload["outcome"] != host.OutcomeExited || last.Payload["result"] != "success" {
		t.Fatalf("terminated payload = %v", last.Payload)
	}
}

func TestResultStateIsSeparateFromExit(t *testing.T) {
	for scenario, want := range map[string]struct {
		outcome string
		result  string
	}{
		"error-exit0":      {host.OutcomeExited, "error"},
		"missing-result":   {host.OutcomeExited, "missing"},
		"duplicate-result": {host.OutcomeExited, "duplicate"},
	} {
		t.Run(scenario, func(t *testing.T) {
			h := stubHost(t, scenario)
			_, stream, err := h.Start(stubSpec(t))
			if err != nil {
				t.Fatal(err)
			}
			events := hosttest.Collect(t, stream)
			last := events[len(events)-1]
			if last.Type != host.EventRunTerminated {
				t.Fatalf("last event = %q", last.Type)
			}
			if last.Payload["outcome"] != want.outcome || last.Payload["result"] != want.result {
				t.Fatalf("terminated payload = %v, want outcome=%q result=%q", last.Payload, want.outcome, want.result)
			}
		})
	}
}

func TestControllerSuppliedIdentityAndActiveStop(t *testing.T) {
	h := stubHost(t, "hang")
	spec := stubSpec(t)
	spec.RunID = "run-durable-001"
	spec.Attempt = 2
	handle, stream, err := h.Start(spec)
	if err != nil {
		t.Fatal(err)
	}
	if handle.RunID != "run-durable-001" || handle.Attempt != 2 || handle.Host != claude.HostName ||
		handle.PID <= 0 || handle.ProcessIdentity == "" {
		t.Fatalf("handle = %+v", handle)
	}
	if first := <-stream; first.Type != host.EventRunStarted || first.RunID != "run-durable-001" || first.Attempt != 2 {
		t.Fatalf("first event = %+v", first)
	}
	select {
	case event := <-stream:
		if event.Type != "session.started" {
			t.Fatalf("second event = %q", event.Type)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("stub did not start")
	}
	if _, dupStream, err := h.Start(spec); !errors.Is(err, host.ErrInvalidSpec) || dupStream != nil {
		t.Fatalf("duplicate active Start error = %v, stream = %v", err, dupStream)
	}
	wrong := handle
	wrong.Attempt = 3
	if err := h.Stop(wrong); !errors.Is(err, host.ErrUnknownRun) {
		t.Fatalf("Stop with wrong active attempt = %v, want ErrUnknownRun", err)
	}
	stopped := make(chan error, 1)
	go func() { stopped <- h.Stop(handle) }()
	rest := hosttest.Collect(t, stream)
	if err := <-stopped; err != nil {
		t.Fatalf("Stop after wrong-attempt refusal: %v", err)
	}
	if len(rest) == 0 || rest[len(rest)-1].Type != host.EventRunTerminated {
		t.Fatalf("missing terminal event: %+v", rest)
	}
	if _, dupStream, err := h.Start(spec); !errors.Is(err, host.ErrInvalidSpec) || dupStream != nil {
		t.Fatalf("duplicate completed Start error = %v, stream = %v", err, dupStream)
	}
	if err := h.Stop(wrong); !errors.Is(err, host.ErrUnknownRun) {
		t.Fatalf("Stop with wrong completed attempt = %v, want ErrUnknownRun", err)
	}
	if err := h.Stop(handle); err != nil {
		t.Fatalf("Stop after completion: %v", err)
	}
}

func TestDefaultPayloadPolicyDigestsNativeContent(t *testing.T) {
	h := policyHost(t, host.PayloadPolicy{}, host.DeliveryPolicy{}, "mixed")
	_, stream, err := h.Start(stubSpec(t))
	if err != nil {
		t.Fatal(err)
	}
	events := hosttest.Collect(t, stream)
	wantText := map[string]bool{}
	for _, event := range events {
		for _, key := range []string{"text", "line", "raw", "input", "argv"} {
			if _, present := event.Payload[key]; present {
				t.Errorf("%s payload retains content field %q: %v", event.Type, key, event.Payload)
			}
		}
		switch event.Type {
		case host.EventRunOutput:
			if bytes, ok := event.Payload["text_bytes"].(int); ok && bytes > 0 {
				wantText[fmt.Sprintf("%v", event.Payload["stream"])] = true
				digest, _ := event.Payload["text_sha256"].(string)
				if len(digest) != 64 {
					t.Errorf("run.output missing text_sha256: %v", event.Payload)
				}
			}
		case "run.result":
			wantText["result"] = true
			if event.Payload["text_bytes"] != len("ok") || event.Payload["text_sha256"] != "2689367b205c16ce32ed4200942b8b8b1e262dfc70d9bc9fbc77c49699a4f1df" {
				t.Errorf("run.result digest = %v", event.Payload)
			}
		case host.EventHostOpaque:
			switch event.Payload["native_type"] {
			case "__invalid_json__":
				wantText["line"] = true
				if event.Payload["line_bytes"] == nil || event.Payload["line_sha256"] == nil {
					t.Errorf("invalid line not digested: %v", event.Payload)
				}
			case "rate_limit_event":
				wantText["raw"] = true
				if event.Payload["raw_bytes"] == nil || event.Payload["raw_sha256"] == nil {
					t.Errorf("opaque raw not digested: %v", event.Payload)
				}
			}
		case "run.tool_use":
			wantText["input"] = true
			if event.Payload["input_bytes"] == nil || event.Payload["input_sha256"] == nil {
				t.Errorf("tool input not digested: %v", event.Payload)
			}
		}
		encoded, _ := json.Marshal(event)
		for _, secret := range []string{"hello from stub", "not json", `"retry_after":1`, "a.txt", "diagnostic", `"ok"`} {
			if strings.Contains(string(encoded), secret) {
				t.Errorf("%s event leaks %q: %s", event.Type, secret, encoded)
			}
		}
	}
	for _, key := range []string{"assistant", "stderr", "result", "line", "raw", "input"} {
		if !wantText[key] {
			t.Errorf("digest scenario did not exercise %q: %v", key, wantText)
		}
	}
}

func TestRawPayloadPolicyIsStillBounded(t *testing.T) {
	small := policyHost(t, host.PayloadPolicy{Content: host.ContentRaw, MaxPayloadBytes: 1024}, host.DeliveryPolicy{}, "success")
	_, stream, err := small.Start(stubSpec(t))
	if err != nil {
		t.Fatal(err)
	}
	events := hosttest.Collect(t, stream)
	found := false
	for _, event := range events {
		if event.Type == "run.result" {
			found = event.Payload["text"] == "done"
		}
	}
	if !found {
		t.Fatal("small raw result text was not retained")
	}

	big := policyHost(t, host.PayloadPolicy{Content: host.ContentRaw, MaxPayloadBytes: 1024}, host.DeliveryPolicy{}, "big-result")
	_, stream, err = big.Start(stubSpec(t))
	if err != nil {
		t.Fatal(err)
	}
	events = hosttest.Collect(t, stream)
	found = false
	for _, event := range events {
		if event.Type == "run.result" {
			found = true
			if _, present := event.Payload["text"]; present {
				t.Fatalf("oversized raw payload retained text: %v", event.Payload)
			}
			if event.Payload["text_bytes"] != 6000 || event.Payload["text_sha256"] == nil {
				t.Fatalf("oversized raw payload not downgraded to digest: %v", event.Payload)
			}
		}
	}
	if !found {
		t.Fatal("missing run.result")
	}
}

func TestPayloadPolicyConfigurationIsValidated(t *testing.T) {
	h := claude.New(claude.Options{
		Path:    os.Args[0],
		Payload: host.PayloadPolicy{Content: "raw-everything"},
	})
	if caps := h.Probe(); caps.Version != "" || caps.Launch != host.Unsupported {
		t.Fatalf("invalid payload policy probe = %+v", caps)
	}
	if _, stream, err := h.Start(stubSpec(t)); !errors.Is(err, host.ErrInvalidSpec) || stream != nil {
		t.Fatalf("Start with invalid payload policy error = %v stream = %v", err, stream)
	}
	h = claude.New(claude.Options{
		Path:     os.Args[0],
		Delivery: host.DeliveryPolicy{MaxSpoolBytes: 1},
	})
	if caps := h.Probe(); caps.Version != "" || caps.Launch != host.Unsupported {
		t.Fatalf("invalid delivery policy probe = %+v", caps)
	}
}

func TestSpooledDeliveryPreservesOrderUnderSlowConsumer(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	// Queue only 8 events so most of the 200 outputs must go through the spool.
	h := policyHost(t, host.PayloadPolicy{}, host.DeliveryPolicy{MaxQueuedEvents: 8, MaxSpoolBytes: 1 << 20}, "spool")
	_, stream, err := h.Start(stubSpec(t))
	if err != nil {
		t.Fatal(err)
	}
	var (
		outputs int
		prevSeq int64
		last    host.Event
	)
	for event := range stream {
		if event.Sequence <= prevSeq {
			t.Fatalf("sequence %d after %d", event.Sequence, prevSeq)
		}
		prevSeq = event.Sequence
		last = event
		if event.Type == host.EventRunOutput && event.Payload["stream"] == "assistant" {
			outputs++
		}
		time.Sleep(500 * time.Microsecond)
	}
	if outputs != 200 {
		t.Fatalf("assistant outputs = %d, want 200", outputs)
	}
	if last.Type != host.EventRunTerminated || last.Payload["outcome"] != host.OutcomeExited || last.Payload["result"] != "success" {
		t.Fatalf("last event = %+v", last)
	}
	if _, dropped := last.Payload["events_dropped"]; dropped {
		t.Fatalf("terminal reports unexpected dropped events: %v", last.Payload)
	}
	entries, err := os.ReadDir(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("spool files left behind: %v", entries)
	}
}

func TestSpoolOverflowCountsDropsAndKeepsTerminal(t *testing.T) {
	ready := filepath.Join(t.TempDir(), "ready")
	h := policyHost(t, host.PayloadPolicy{}, host.DeliveryPolicy{MaxQueuedEvents: 4, MaxSpoolBytes: 4096}, "storm",
		"ORCH_CLAUDE_STUB_READYFILE="+ready)
	handle, stream, err := h.Start(stubSpec(t))
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("storm stub did not finish writing")
		}
		time.Sleep(10 * time.Millisecond)
	}
	stopped := make(chan error, 1)
	go func() { stopped <- h.Stop(handle) }()
	select {
	case err := <-stopped:
		if err != nil {
			t.Fatalf("Stop: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Stop blocked with full spool")
	}
	events := hosttest.Collect(t, stream)
	if len(events) < 2 {
		t.Fatalf("events = %d, want at least started and terminated", len(events))
	}
	var prevSeq int64
	outputs := 0
	for _, event := range events {
		if event.Sequence <= prevSeq {
			t.Fatalf("sequence %d after %d", event.Sequence, prevSeq)
		}
		prevSeq = event.Sequence
		if event.Type == host.EventRunOutput {
			outputs++
		}
	}
	last := events[len(events)-1]
	if last.Type != host.EventRunTerminated || last.Payload["outcome"] != host.OutcomeCancelled {
		t.Fatalf("last event = %+v", last)
	}
	dropped, ok := last.Payload["events_dropped"].(int64)
	if !ok {
		switch v := last.Payload["events_dropped"].(type) {
		case int:
			dropped = int64(v)
		case float64:
			dropped = int64(v)
		default:
			t.Fatalf("terminal missing events_dropped: %v", last.Payload)
		}
	}
	if dropped <= 0 || outputs >= 500 {
		t.Fatalf("outputs=%d events_dropped=%d payload=%v", outputs, dropped, last.Payload)
	}
}

func TestSpoolOpenFailureStillTerminatesAndCountsDrops(t *testing.T) {
	ready := filepath.Join(t.TempDir(), "ready")
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "missing", "temp"))
	h := policyHost(t, host.PayloadPolicy{}, host.DeliveryPolicy{MaxQueuedEvents: 8, MaxSpoolBytes: 4096}, "spool",
		"ORCH_CLAUDE_STUB_READYFILE="+ready)
	_, stream, err := h.Start(stubSpec(t))
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("spool stub did not finish writing")
		}
		time.Sleep(10 * time.Millisecond)
	}
	// Give the supervisor time to attempt the final terminal append while
	// the consumer is still stalled.
	time.Sleep(100 * time.Millisecond)
	events := hosttest.Collect(t, stream)
	if len(events) == 0 {
		t.Fatal("no events delivered")
	}
	last := events[len(events)-1]
	if last.Type != host.EventRunTerminated || last.Payload["outcome"] != host.OutcomeExited {
		t.Fatalf("last event = %+v", last)
	}
	if last.Payload["spool_failed"] != true {
		t.Fatalf("terminal missing spool_failed: %v", last.Payload)
	}
	dropped, _ := last.Payload["events_dropped"].(int64)
	if dropped == 0 {
		if v, ok := last.Payload["events_dropped"].(int); ok {
			dropped = int64(v)
		}
	}
	if dropped == 0 {
		t.Fatalf("terminal missing events_dropped: %v", last.Payload)
	}
	if len(events) >= 200 {
		t.Fatalf("delivered %d events despite failed spool; drops were not enforced", len(events))
	}
}

func TestPayloadDigestMatchesEncoding(t *testing.T) {
	sum := sha256.Sum256([]byte("ok"))
	if got := hex.EncodeToString(sum[:]); got != "2689367b205c16ce32ed4200942b8b8b1e262dfc70d9bc9fbc77c49699a4f1df" {
		t.Fatalf("sha256 fixture mismatch: %s", got)
	}
}

func processAliveOrZombie(pid int) bool {
	if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
		return false
	}
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return false
	}
	// The state field follows the comm field, which may contain spaces inside
	// parentheses; the last ')' ends it.
	text := string(data)
	idx := strings.LastIndexByte(text, ')')
	if idx < 0 || idx+2 >= len(text) {
		return false
	}
	state := text[idx+2]
	return state != 'Z' && state != 'X'
}

func TestManagedArgs(t *testing.T) {
	h := stubHost(t, "success", "TEST_MANAGED_ARGS=1")
	spec := stubSpec(t)
	spec.Model = "fixture-model"
	spec.MaxCostNUSD = 125000001
	_, stream, err := h.Start(spec)
	if err != nil {
		t.Fatal(err)
	}
	events := hosttest.Collect(t, stream)
	if last := events[len(events)-1]; last.Payload["result"] != "success" {
		t.Fatal(last)
	}
	resume := stubResumeSpec(t)
	resume.RunID = "M-001-run-2"
	resume.Attempt = 2
	resume.Model = spec.Model
	resume.MaxCostNUSD = 125000001
	_, stream, err = h.Resume(resume)
	if err != nil {
		t.Fatal(err)
	}
	events = hosttest.Collect(t, stream)
	if last := events[len(events)-1]; last.Payload["result"] != "success" {
		t.Fatal(last)
	}
	spec.Model = "--other"
	if _, _, err = h.Start(spec); err == nil {
		t.Fatal("invalid model")
	}
}

func TestRegistrationGate(t *testing.T) {
	h := stubHost(t, "success")
	denied := errors.New("registration denied")
	calls := 0
	record := func(pid int, id string) error {
		if pid <= 0 || id == "" {
			t.Fatal("empty process identity")
		}
		calls++
		return denied
	}
	launch := stubSpec(t)
	launch.RegisterProcess = record
	if _, _, err := h.Start(launch); !errors.Is(err, denied) {
		t.Fatal(err)
	}
	resume := stubResumeSpec(t)
	resume.RunID = "retry"
	resume.Attempt = 2
	resume.RegisterProcess = record
	if _, _, err := h.Resume(resume); !errors.Is(err, denied) {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatal(calls)
	}
	var pid int
	launch.RegisterProcess = func(n int, id string) error { pid = n; return nil }
	handle, stream, err := h.Start(launch)
	if err != nil || handle.PID != pid {
		t.Fatal(handle, err)
	}
	events := hosttest.Collect(t, stream)
	if events[len(events)-1].Payload["outcome"] != host.OutcomeExited {
		t.Fatal(events)
	}
}
