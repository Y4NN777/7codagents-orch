package codex_test

import (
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
	"github.com/Y4NN777/7codagents-orch/internal/host/codex"
	"github.com/Y4NN777/7codagents-orch/internal/host/hosttest"
)

const (
	stubPrompt = "do the codex thing"
	initLine   = `{"type":"thread.started","thread_id":"thread-stub-1"}`
	doneLine   = `{"type":"turn.completed","usage":{"input_tokens":10,"output_tokens":2}}`
)

func TestMain(m *testing.M) {
	if os.Getenv("ORCH_CODEX_STUB") == "1" {
		os.Exit(runStub())
	}
	os.Exit(m.Run())
}

func runStub() int {
	if os.Getenv("ORCH_CODEX_STUB_ROLE") == "child" {
		signal.Ignore(syscall.SIGTERM)
		time.Sleep(30 * time.Second)
		return 0
	}
	args := os.Args[1:]
	if len(args) == 1 && args[0] == "--version" {
		if leak := os.Getenv("ORCH_CODEX_STUB_PROBE_LEAK"); leak != "" {
			fmt.Println(leak)
		} else {
			fmt.Println("codex-cli 0.176.0-stub")
		}
		return 0
	}
	launchArgs := []string{"exec", "--json", "--sandbox", "workspace-write", "--skip-git-repo-check", "-"}
	resumeArgs := []string{"exec", "resume", "--json", "--skip-git-repo-check", "thread-stub-1", "-"}
	if os.Getenv("TEST_MANAGED_ARGS") == "1" {
		launchArgs = []string{"exec", "--json", "--sandbox", "workspace-write", "--skip-git-repo-check", "--model", "fixture-model", "-"}
		resumeArgs = []string{"exec", "resume", "--json", "--skip-git-repo-check", "--model", "fixture-model", "thread-stub-1", "-"}
	}
	if os.Getenv("TEST_ROLLING") == "1" {
		resumeArgs = append([]string{"exec", "--sandbox", "workspace-write"}, resumeArgs[1:]...)
	}
	if !reflect.DeepEqual(args, launchArgs) && !(os.Getenv("ORCH_CODEX_STUB_ALLOW_RESUME") == "1" && reflect.DeepEqual(args, resumeArgs)) {
		fmt.Fprintf(os.Stderr, "codex stub: unexpected argv %q\n", args)
		return 2
	}
	prompt, err := io.ReadAll(os.Stdin)
	if err != nil {
		fmt.Fprintf(os.Stderr, "codex stub: read prompt: %v\n", err)
		return 2
	}
	if expected := os.Getenv("ORCH_CODEX_STUB_EXPECT_PROMPT"); expected != "" && string(prompt) != expected {
		fmt.Fprintln(os.Stderr, "codex stub: prompt did not match expected stdin")
		return 2
	}
	scenario := os.Getenv("ORCH_CODEX_STUB_SCENARIO")
	if scenario == "local-resume" {
		path := filepath.Join(os.Getenv("CODEX_HOME"), "sessions", "2026", "12", "29", "rollout-stub-thread-stub-1.jsonl")
		if reflect.DeepEqual(args, resumeArgs) {
			if data, err := os.ReadFile(path); err != nil || string(data) != "session" {
				return 1
			}
		} else if os.MkdirAll(filepath.Dir(path), 0700) != nil || os.WriteFile(path, []byte("session"), 0600) != nil {
			return 2
		}
		scenario = "success"
	}
	if scenario == "state-check" {
		codexHome := os.Getenv("CODEX_HOME")
		home := os.Getenv("HOME")
		if codexHome == "" || codexHome != home {
			fmt.Fprintln(os.Stderr, "codex stub: HOME and CODEX_HOME must name the same non-empty state directory")
			return 2
		}
		if codexHome == os.Getenv("ORCH_CODEX_STUB_SOURCE") {
			fmt.Fprintln(os.Stderr, "codex stub: CODEX_HOME points at the source instead of a disposable copy")
			return 2
		}
		auth, err := os.ReadFile(filepath.Join(codexHome, "auth.json"))
		if err != nil || string(auth) != "{\"token\":\"fake-secret\"}" {
			fmt.Fprintln(os.Stderr, "codex stub: fake auth.json was not copied into the disposable state")
			return 2
		}
		if _, err := os.Stat(filepath.Join(codexHome, "config.toml")); err != nil {
			fmt.Fprintln(os.Stderr, "codex stub: config.toml was not copied into the disposable state")
			return 2
		}
		if _, err := os.Lstat(filepath.Join(codexHome, "link")); !os.IsNotExist(err) {
			fmt.Fprintln(os.Stderr, "codex stub: symlink from source should not be copied")
			return 2
		}
		if err := os.WriteFile(filepath.Join(codexHome, "session-created"), []byte("ok"), 0o600); err != nil {
			fmt.Fprintln(os.Stderr, "codex stub: disposable state is not writable")
			return 2
		}
		locked := filepath.Join(codexHome, "locked")
		if err := os.Mkdir(locked, 0o700); err != nil {
			fmt.Fprintln(os.Stderr, "codex stub: create locked state directory:", err)
			return 2
		}
		if err := os.WriteFile(filepath.Join(locked, "entry"), []byte("x"), 0o600); err != nil {
			fmt.Fprintln(os.Stderr, "codex stub: create locked state entry:", err)
			return 2
		}
		if err := os.Chmod(locked, 0); err != nil {
			fmt.Fprintln(os.Stderr, "codex stub: lock state directory:", err)
			return 2
		}
	}
	if log := os.Getenv("ORCH_CODEX_STUB_STATE_LOG"); log != "" {
		if err := os.WriteFile(log, []byte(os.Getenv("CODEX_HOME")), 0o600); err != nil {
			fmt.Fprintf(os.Stderr, "codex stub: write state log: %v\n", err)
			return 2
		}
	}
	switch scenario {
	case "success", "state-check":
		fmt.Println(initLine)
		fmt.Println(`{"type":"turn.started"}`)
		fmt.Println(`{"type":"item.completed","item":{"id":"item-1","type":"agent_message","text":"hello from codex"}}`)
		fmt.Println(`{"type":"item.completed","item":{"id":"item-2","type":"command_execution","command":"echo hi","status":"completed","exit_code":0}}`)
		fmt.Println(`{"type":"item.completed","item":{"id":"item-3","type":"reasoning","text":"thinking hard"}}`)
		fmt.Println(doneLine)
		return 0
	case "failure":
		fmt.Println(initLine)
		fmt.Println(`{"type":"turn.failed","error":{"message":"boom"}}`)
		return 1
	case "mixed":
		fmt.Println(initLine)
		fmt.Println("not json")
		fmt.Println(`{"type":"unknown_record","secret":"raw-secret"}`)
		fmt.Println(`{"type":"item.completed","item":{"type":"mystery","secret":"item-secret"}}`)
		fmt.Println(`{"type":"error","message":"error-secret"}`)
		fmt.Println(`{"type":"item.completed","item":{"id":"item-1","type":"agent_message","text":"hello-secret"}}`)
		fmt.Println(`{"type":"item.completed","item":{"id":"item-2","type":"command_execution","command":"echo secret","status":"completed"}}`)
		fmt.Println(`{"type":"item.completed","item":{"id":"item-3","type":"file_change","changes":[{"path":"a.txt","secret":"change-secret"}]}}`)
		fmt.Println(`{"type":"item.completed","item":{"id":"item-4","type":"mcp_tool_call","server":"srv","tool":"tool","arguments":{"secret":"arg-secret"}}}`)
		fmt.Println(`{"type":"item.completed","item":{"id":"item-5","type":"web_search","query":"query-secret"}}`)
		fmt.Fprintln(os.Stderr, "stderr-secret")
		fmt.Println(doneLine)
		return 0
	case "big-message":
		fmt.Println(initLine)
		fmt.Println(`{"type":"item.completed","item":{"id":"item-1","type":"agent_message","text":"` + strings.Repeat("s", 6000) + `"}}`)
		fmt.Println(doneLine)
		return 0
	case "oversize":
		fmt.Println(initLine)
		fmt.Println(strings.Repeat("x", 1100*1024))
		fmt.Println(doneLine)
		return 0
	case "error-exit0":
		fmt.Println(initLine)
		fmt.Println(`{"type":"turn.failed","error":{"message":"bad"}}`)
		return 0
	case "missing-result":
		fmt.Println(initLine)
		return 0
	case "duplicate-result":
		fmt.Println(initLine)
		fmt.Println(doneLine)
		fmt.Println(doneLine)
		return 0
	case "hang":
		signal.Ignore(syscall.SIGTERM)
		fmt.Println(initLine)
		time.Sleep(30 * time.Second)
		return 0
	case "hang-child":
		child := exec.Command(os.Args[0], "child")
		child.Env = append(os.Environ(), "ORCH_CODEX_STUB=1", "ORCH_CODEX_STUB_ROLE=child")
		if err := child.Start(); err != nil {
			fmt.Fprintf(os.Stderr, "codex stub: start child: %v\n", err)
			return 2
		}
		if pidfile := os.Getenv("ORCH_CODEX_STUB_PIDFILE"); pidfile != "" {
			if err := os.WriteFile(pidfile, []byte(strconv.Itoa(child.Process.Pid)), 0o600); err != nil {
				return 2
			}
		}
		signal.Ignore(syscall.SIGTERM)
		fmt.Println(initLine)
		time.Sleep(30 * time.Second)
		return 0
	case "storm":
		signal.Ignore(syscall.SIGTERM)
		for i := 0; i < 500; i++ {
			fmt.Fprintf(os.Stderr, "storm-%d\n", i)
		}
		if ready := os.Getenv("ORCH_CODEX_STUB_READYFILE"); ready != "" {
			if err := os.WriteFile(ready, []byte("ready\n"), 0o600); err != nil {
				return 2
			}
		}
		time.Sleep(30 * time.Second)
		return 0
	default:
		fmt.Fprintln(os.Stderr, "codex stub: unknown scenario")
		return 2
	}
}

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

func stubHost(t *testing.T, scenario string, extraEnv ...string) *codex.Host {
	t.Helper()
	env := []string{
		"ORCH_CODEX_STUB=1",
		"ORCH_CODEX_STUB_SCENARIO=" + scenario,
		"ORCH_CODEX_STUB_EXPECT_PROMPT=" + stubPrompt,
		"ORCH_CODEX_STUB_ALLOW_RESUME=1",
	}
	env = append(env, extraEnv...)
	fixed := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	return codex.New(codex.Options{
		Path:          os.Args[0],
		SingleResume:  scenario == "local-resume",
		RollingResume: len(extraEnv) == 1 && extraEnv[0] == "TEST_ROLLING=1",
		Env:           env,
		ProbeEnv:      []string{"ORCH_CODEX_STUB=1"},
		IsolationPath: stubIsolation(t),
		Grace:         100 * time.Millisecond,
		Clock:         func() time.Time { return fixed },
		Payload:       host.PayloadPolicy{Content: host.ContentRaw},
	})
}

func policyHost(t *testing.T, policy host.PayloadPolicy, delivery host.DeliveryPolicy, scenario string, extraEnv ...string) *codex.Host {
	t.Helper()
	env := []string{
		"ORCH_CODEX_STUB=1",
		"ORCH_CODEX_STUB_SCENARIO=" + scenario,
		"ORCH_CODEX_STUB_EXPECT_PROMPT=" + stubPrompt,
	}
	env = append(env, extraEnv...)
	return codex.New(codex.Options{
		Path:          os.Args[0],
		Env:           env,
		ProbeEnv:      []string{"ORCH_CODEX_STUB=1"},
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
		NativeSessionID: "thread-stub-1",
		Deadline:        time.Now().Add(time.Minute),
	}
}

func TestCodexConformance(t *testing.T) {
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

func TestProbeAndCapabilities(t *testing.T) {
	caps := stubHost(t, "success").Probe()
	if caps.Host != codex.HostName || caps.Version != "codex-cli 0.176.0-stub" ||
		caps.Launch != host.Advisory || caps.Resume != host.Advisory ||
		caps.EventStream != host.Advisory || caps.Stop != host.Enforced {
		t.Fatalf("probe = %+v", caps)
	}
	missing := codex.New(codex.Options{Path: filepath.Join(t.TempDir(), "no-such-codex")}).Probe()
	if missing.Version != "" || missing.Launch != host.Unsupported || missing.Stop != host.Unsupported || missing.Detail == "" {
		t.Fatalf("missing binary probe = %+v", missing)
	}
	unavailable := codex.New(codex.Options{
		Path:          os.Args[0],
		Env:           []string{"ORCH_CODEX_STUB=1", "ORCH_CODEX_STUB_SCENARIO=success"},
		ProbeEnv:      []string{"ORCH_CODEX_STUB=1"},
		IsolationPath: filepath.Join(t.TempDir(), "missing-boundary"),
	})
	caps = unavailable.Probe()
	if caps.Version != "codex-cli 0.176.0-stub" || caps.Launch != host.Unsupported ||
		caps.Resume != host.Unsupported || caps.Stop != host.Unsupported || caps.EventStream != host.Unsupported ||
		!strings.Contains(caps.Detail, "isolation boundary unavailable") {
		t.Fatalf("probe without isolation = %+v", caps)
	}
	if handle, stream, err := unavailable.Start(stubSpec(t)); !errors.Is(err, host.ErrIsolationUnavailable) || handle != (host.RunHandle{}) || stream != nil {
		t.Fatalf("Start without isolation = handle %+v stream %v err %v", handle, stream, err)
	}
	failing := filepath.Join(t.TempDir(), "failing-boundary")
	if err := os.WriteFile(failing, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	h := codex.New(codex.Options{Path: os.Args[0], Env: []string{"ORCH_CODEX_STUB=1", "ORCH_CODEX_STUB_SCENARIO=success"}, ProbeEnv: []string{"ORCH_CODEX_STUB=1"}, IsolationPath: failing})
	if handle, stream, err := h.Start(stubSpec(t)); !errors.Is(err, host.ErrIsolationUnavailable) || handle != (host.RunHandle{}) || stream != nil {
		t.Fatalf("Start with failing boundary = handle %+v stream %v err %v", handle, stream, err)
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
		"negative attempt":   func(s *host.LaunchSpec) { s.Attempt = -1 },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			spec := stubSpec(t)
			mutate(&spec)
			handle, stream, err := h.Start(spec)
			if !errors.Is(err, host.ErrInvalidSpec) || handle != (host.RunHandle{}) || stream != nil {
				t.Fatalf("Start = handle %+v stream %v err %v", handle, stream, err)
			}
		})
	}
	file := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	spec := stubSpec(t)
	spec.Workspace = file
	if _, _, err := h.Start(spec); !errors.Is(err, host.ErrInvalidSpec) {
		t.Fatalf("file workspace err = %v", err)
	}
}

func TestSuccessNormalizationAndBoundary(t *testing.T) {
	log := filepath.Join(t.TempDir(), "boundary.args")
	h := stubHost(t, "success", "ORCH_BOUNDARY_LOG="+log)
	spec := stubSpec(t)
	handle, stream, err := h.Start(spec)
	if err != nil {
		t.Fatal(err)
	}
	events := hosttest.Collect(t, stream)
	wantTypes := []string{host.EventRunStarted, "session.started", "turn.started", host.EventRunOutput, "run.tool_use", "run.reasoning", "run.result", host.EventRunTerminated}
	if len(events) != len(wantTypes) {
		t.Fatalf("got %d events, want %d: %+v", len(events), len(wantTypes), events)
	}
	for i, want := range wantTypes {
		if events[i].Type != want {
			t.Fatalf("event %d type = %q, want %q", i, events[i].Type, want)
		}
	}
	if events[1].Payload["session_id"] != "thread-stub-1" {
		t.Fatalf("session.started = %+v", events[1].Payload)
	}
	if events[3].Payload["stream"] != "assistant" || events[3].Payload["text"] != "hello from codex" {
		t.Fatalf("run.output = %+v", events[3].Payload)
	}
	if events[4].Payload["name"] != "command" || events[4].Payload["command"] != "echo hi" || events[4].Payload["exit_code"] != 0 {
		t.Fatalf("tool use = %+v", events[4].Payload)
	}
	if events[5].Payload["text"] != "thinking hard" {
		t.Fatalf("reasoning = %+v", events[5].Payload)
	}
	if events[6].Payload["subtype"] != "turn.completed" {
		t.Fatalf("result = %+v", events[6].Payload)
	}
	last := events[len(events)-1]
	if last.Payload["outcome"] != host.OutcomeExited || last.Payload["result"] != "success" ||
		last.Payload["session_id"] != "thread-stub-1" || last.Payload["exit_code"] != 0 {
		t.Fatalf("terminal = %+v", last)
	}
	if handle.RunID == "" || handle.Attempt != 1 || handle.Host != codex.HostName || handle.PID <= 0 || handle.ProcessIdentity == "" {
		t.Fatalf("handle = %+v", handle)
	}
	if events[0].Payload["pid"] != handle.PID || events[0].Payload["process_identity"] != handle.ProcessIdentity {
		t.Fatalf("started identity = %+v", events[0].Payload)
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
	wantBefore := []string{
		"--die-with-parent", "--unshare-pid", "--unshare-ipc", "--unshare-uts", "--ro-bind", "/", "/",
		"--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp",
		"--bind", workspace, workspace,
	}
	wantAfter := []string{
		"--chdir", workspace, "--",
		os.Args[0], "exec", "--json", "--sandbox", "workspace-write", "--skip-git-repo-check", "-",
	}
	if len(gotArgs) != len(wantBefore)+3+len(wantAfter) {
		t.Fatalf("boundary argv = %q, want %d args", gotArgs, len(wantBefore)+3+len(wantAfter))
	}
	if !reflect.DeepEqual(gotArgs[:len(wantBefore)], wantBefore) {
		t.Fatalf("boundary argv prefix = %q, want %q", gotArgs[:len(wantBefore)], wantBefore)
	}
	stateArgs := gotArgs[len(wantBefore) : len(wantBefore)+3]
	if stateArgs[0] != "--bind" || !filepath.IsAbs(stateArgs[1]) || stateArgs[1] != stateArgs[2] {
		t.Fatalf("disposable state bind = %q", stateArgs)
	}
	if !strings.Contains(filepath.Base(stateArgs[1]), "orch-codex-home-") {
		t.Fatalf("disposable state dir = %q, want orch-codex-home-* pattern", stateArgs[1])
	}
	if !reflect.DeepEqual(gotArgs[len(wantBefore)+3:], wantAfter) {
		t.Fatalf("boundary argv suffix = %q, want %q", gotArgs[len(wantBefore)+3:], wantAfter)
	}
	if _, err := os.Stat(stateArgs[1]); !os.IsNotExist(err) {
		t.Fatalf("disposable state dir %q still exists after run: %v", stateArgs[1], err)
	}
	if err := h.Stop(handle); err != nil {
		t.Fatalf("Stop completed run: %v", err)
	}
}

func stateStubHost(t *testing.T, scenario, source string, extraEnv ...string) *codex.Host {
	t.Helper()
	root := filepath.Join(t.TempDir(), "state-root")
	env := []string{
		"ORCH_CODEX_STUB=1",
		"ORCH_CODEX_STUB_SCENARIO=" + scenario,
		"ORCH_CODEX_STUB_EXPECT_PROMPT=" + stubPrompt,
		"ORCH_CODEX_STUB_ALLOW_RESUME=1",
		"ORCH_CODEX_STUB_SOURCE=" + source,
	}
	env = append(env, extraEnv...)
	return codex.New(codex.Options{
		Path:          os.Args[0],
		Env:           env,
		ProbeEnv:      []string{"ORCH_CODEX_STUB=1"},
		IsolationPath: stubIsolation(t),
		StateSource:   source,
		StateRoot:     root,
		Grace:         100 * time.Millisecond,
		Clock:         func() time.Time { return time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC) },
		Payload:       host.PayloadPolicy{Content: host.ContentRaw},
	})
}

func fakeStateSource(t *testing.T) string {
	t.Helper()
	base := t.TempDir()
	src := filepath.Join(base, "codex-source")
	if err := os.MkdirAll(filepath.Join(src, "nested"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "auth.json"), []byte(`{"token":"fake-secret"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "config.toml"), []byte("model = \"fake\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "nested", "state.txt"), []byte("nested"), 0o600); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(base, "outside-secret")
	if err := os.WriteFile(outside, []byte("outside-secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(src, "link")); err != nil {
		t.Fatal(err)
	}
	return src
}

func TestDisposableCodexHomeCopiesFakeCredentialsAndCleansUp(t *testing.T) {
	source := fakeStateSource(t)
	stateLog := filepath.Join(t.TempDir(), "state-path")
	boundaryLog := filepath.Join(t.TempDir(), "boundary.args")
	h := stateStubHost(t, "state-check", source, "ORCH_CODEX_STUB_STATE_LOG="+stateLog, "ORCH_BOUNDARY_LOG="+boundaryLog)
	spec := stubSpec(t)
	handle, stream, err := h.Start(spec)
	if err != nil {
		t.Fatal(err)
	}
	events := hosttest.Collect(t, stream)
	if last := events[len(events)-1]; last.Type != host.EventRunTerminated || last.Payload["outcome"] != host.OutcomeExited || last.Payload["result"] != "success" {
		t.Fatalf("terminal = %+v", last)
	}
	if err := h.Stop(handle); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	stateDirBytes, err := os.ReadFile(stateLog)
	if err != nil {
		t.Fatal(err)
	}
	stateDir := strings.TrimSpace(string(stateDirBytes))
	if stateDir == "" || stateDir == source {
		t.Fatalf("state dir = %q, source = %q", stateDir, source)
	}
	if _, err := os.Stat(stateDir); !os.IsNotExist(err) {
		t.Fatalf("disposable state dir %q remains after run: %v", stateDir, err)
	}
	auth, err := os.ReadFile(filepath.Join(source, "auth.json"))
	if err != nil || string(auth) != `{"token":"fake-secret"}` {
		t.Fatalf("source credentials changed: %q err=%v", auth, err)
	}
	if _, err := os.Lstat(filepath.Join(source, "link")); err != nil {
		t.Fatalf("source symlink changed: %v", err)
	}
	workspace, err := filepath.Abs(spec.Workspace)
	if err != nil {
		t.Fatal(err)
	}
	if rel, err := filepath.Rel(workspace, stateDir); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		t.Fatalf("state dir %q is inside workspace %q", stateDir, workspace)
	}
	err = filepath.WalkDir(workspace, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Name() == "auth.json" || d.Name() == "config.toml" {
			t.Errorf("credential/config file %q was written into the workspace", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	boundaryArgs, err := os.ReadFile(boundaryLog)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(boundaryArgs), "\n"), "\n")
	foundStateBind := false
	for i := 0; i+2 < len(lines); i++ {
		if lines[i] == "--bind" && lines[i+1] == stateDir && lines[i+2] == stateDir {
			foundStateBind = true
		}
	}
	if !foundStateBind {
		t.Fatalf("boundary argv did not bind disposable state %q writable: %q", stateDir, lines)
	}
	encoded, _ := json.Marshal(events)
	if strings.Contains(string(encoded), "fake-secret") {
		t.Fatalf("fake credential leaked into events: %s", encoded)
	}
}

func TestDisposableCodexHomeCleansUpAfterFailedRun(t *testing.T) {
	source := fakeStateSource(t)
	stateLog := filepath.Join(t.TempDir(), "state-path")
	h := stateStubHost(t, "failure", source, "ORCH_CODEX_STUB_STATE_LOG="+stateLog)
	_, stream, err := h.Start(stubSpec(t))
	if err != nil {
		t.Fatal(err)
	}
	events := hosttest.Collect(t, stream)
	last := events[len(events)-1]
	if last.Payload["outcome"] != host.OutcomeFailed || last.Payload["exit_code"] != 1 {
		t.Fatalf("terminal = %+v", last)
	}
	stateDirBytes, err := os.ReadFile(stateLog)
	if err != nil {
		t.Fatal(err)
	}
	if stateDir := strings.TrimSpace(string(stateDirBytes)); stateDir == "" {
		t.Fatal("stub did not record state dir")
	} else if _, err := os.Stat(stateDir); !os.IsNotExist(err) {
		t.Fatalf("disposable state dir %q remains after failed run: %v", stateDir, err)
	}
}

func TestStateRootSymlinkIntoWorkspaceIsRejected(t *testing.T) {
	source := fakeStateSource(t)
	base := t.TempDir()
	workspace := filepath.Join(base, "ws")
	if err := os.MkdirAll(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(base, "alias")
	if err := os.Symlink(workspace, alias); err != nil {
		t.Fatal(err)
	}
	h := codex.New(codex.Options{
		Path:          os.Args[0],
		Env:           []string{"ORCH_CODEX_STUB=1", "ORCH_CODEX_STUB_SCENARIO=state-check", "ORCH_CODEX_STUB_SOURCE=" + source},
		ProbeEnv:      []string{"ORCH_CODEX_STUB=1"},
		IsolationPath: stubIsolation(t),
		StateSource:   source,
		StateRoot:     filepath.Join(alias, "state"),
	})
	spec := stubSpec(t)
	spec.Workspace = workspace
	if handle, stream, err := h.Start(spec); !errors.Is(err, host.ErrInvalidSpec) || handle != (host.RunHandle{}) || stream != nil {
		t.Fatalf("Start with symlinked state root inside workspace = handle %+v stream %v err %v", handle, stream, err)
	}
	entries, err := os.ReadDir(workspace)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("rejected symlinked state root created %d workspace entries", len(entries))
	}
}

func TestStateRootInsideWorkspaceIsRejected(t *testing.T) {
	source := fakeStateSource(t)
	workspace := t.TempDir()
	h := codex.New(codex.Options{
		Path:          os.Args[0],
		Env:           []string{"ORCH_CODEX_STUB=1", "ORCH_CODEX_STUB_SCENARIO=success"},
		ProbeEnv:      []string{"ORCH_CODEX_STUB=1"},
		IsolationPath: stubIsolation(t),
		StateSource:   source,
		StateRoot:     filepath.Join(workspace, "state"),
	})
	spec := stubSpec(t)
	spec.Workspace = workspace
	if handle, stream, err := h.Start(spec); !errors.Is(err, host.ErrInvalidSpec) || handle != (host.RunHandle{}) || stream != nil {
		t.Fatalf("Start with state root inside workspace = handle %+v stream %v err %v", handle, stream, err)
	}
	if _, err := os.Stat(filepath.Join(workspace, "state")); !os.IsNotExist(err) {
		t.Fatalf("rejected state root was created inside workspace: %v", err)
	}
}

func stageTestBinary(t *testing.T) string {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skip("a writable home directory is required to stage the stub outside the boundary's fresh /tmp")
	}
	dir, err := os.MkdirTemp(home, ".orch-real-test-")
	if err != nil {
		t.Fatalf("stage stub dir: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	src, err := os.Open(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	dstPath := filepath.Join(dir, "codex.test")
	dst, err := os.OpenFile(dstPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		t.Fatal(err)
	}
	if err := dst.Close(); err != nil {
		t.Fatal(err)
	}
	return dstPath
}

func TestRealBoundaryDisposableState(t *testing.T) {
	if os.Getenv("ORCH_TEST_REAL_ISOLATION") != "1" {
		t.Skip("real isolation check is opt-in (set ORCH_TEST_REAL_ISOLATION=1 where bwrap is usable)")
	}
	source := fakeStateSource(t)
	root := filepath.Join(t.TempDir(), "state-root")
	workspace := t.TempDir()
	stateLog := filepath.Join(workspace, "state-path.txt")
	h := codex.New(codex.Options{
		Path: stageTestBinary(t),
		Env: []string{
			"ORCH_CODEX_STUB=1",
			"ORCH_CODEX_STUB_SCENARIO=state-check",
			"ORCH_CODEX_STUB_EXPECT_PROMPT=" + stubPrompt,
			"ORCH_CODEX_STUB_SOURCE=" + source,
			"ORCH_CODEX_STUB_STATE_LOG=" + stateLog,
		},
		ProbeEnv:    []string{"ORCH_CODEX_STUB=1"},
		StateSource: source,
		StateRoot:   root,
	})
	spec := stubSpec(t)
	spec.Workspace = workspace
	handle, stream, err := h.Start(spec)
	if err != nil {
		t.Fatalf("real-boundary Start: %v", err)
	}
	events := hosttest.Collect(t, stream)
	if last := events[len(events)-1]; last.Payload["outcome"] != host.OutcomeExited || last.Payload["result"] != "success" {
		t.Fatalf("real-boundary terminal = %+v", last)
	}
	if err := h.Stop(handle); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	stateDirBytes, err := os.ReadFile(stateLog)
	if err != nil {
		t.Fatalf("stub did not record its writable CODEX_HOME under real bwrap: %v", err)
	}
	stateDir := strings.TrimSpace(string(stateDirBytes))
	if stateDir == "" || stateDir == source {
		t.Fatalf("real-boundary state dir = %q", stateDir)
	}
	if _, err := os.Stat(stateDir); !os.IsNotExist(err) {
		t.Fatalf("real-boundary disposable state %q remains after run: %v", stateDir, err)
	}
}

func TestPreflightChecksCodexStateAndBoundary(t *testing.T) {
	noSource := codex.New(codex.Options{
		Path:          os.Args[0],
		ProbeEnv:      []string{"ORCH_CODEX_STUB=1"},
		IsolationPath: stubIsolation(t),
		StateRoot:     t.TempDir(),
	})
	if err := noSource.Preflight(); !errors.Is(err, host.ErrInvalidSpec) || !strings.Contains(err.Error(), "state source") {
		t.Fatalf("Preflight without state source = %v", err)
	}
	invalidSource := codex.New(codex.Options{Path: os.Args[0], StateSource: filepath.Join(t.TempDir(), "missing")})
	if caps := invalidSource.Probe(); caps.Version != "" || caps.Launch != host.Unsupported || caps.Detail == "" {
		t.Fatalf("invalid source probe = %+v", caps)
	}
	source := fakeStateSource(t)
	rootAlias := filepath.Join(t.TempDir(), "root-alias")
	if err := os.Symlink(string(filepath.Separator), rootAlias); err != nil {
		t.Fatal(err)
	}
	rootAliasHost := codex.New(codex.Options{
		Path:          os.Args[0],
		ProbeEnv:      []string{"ORCH_CODEX_STUB=1"},
		IsolationPath: stubIsolation(t),
		StateSource:   source,
		StateRoot:     rootAlias,
	})
	if err := rootAliasHost.Preflight(); !errors.Is(err, host.ErrInvalidSpec) {
		t.Fatalf("Preflight with state root symlinked to / = %v, want ErrInvalidSpec", err)
	}
	root := filepath.Join(t.TempDir(), "state-root")
	h := codex.New(codex.Options{
		Path:          os.Args[0],
		ProbeEnv:      []string{"ORCH_CODEX_STUB=1"},
		IsolationPath: stubIsolation(t),
		StateSource:   source,
		StateRoot:     root,
	})
	if err := h.Preflight(); err != nil {
		t.Fatalf("Preflight = %v", err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "orch-codex-home-") {
			t.Fatalf("Preflight left disposable state %q behind", entry.Name())
		}
	}
}

func TestDefaultPayloadPolicyDigestsNativeContent(t *testing.T) {
	h := policyHost(t, host.PayloadPolicy{}, host.DeliveryPolicy{}, "mixed")
	_, stream, err := h.Start(stubSpec(t))
	if err != nil {
		t.Fatal(err)
	}
	events := hosttest.Collect(t, stream)
	encoded, _ := json.Marshal(events)
	for _, secret := range []string{"stderr-secret", "hello-secret", "raw-secret", "item-secret", "error-secret", "echo secret", "change-secret", "arg-secret", "query-secret"} {
		if strings.Contains(string(encoded), secret) {
			t.Errorf("default digest policy leaked %q", secret)
		}
	}
	var output, result, tool bool
	for _, ev := range events {
		switch ev.Type {
		case host.EventRunOutput:
			if ev.Payload["stream"] == "assistant" && ev.Payload["text_bytes"] == nil && ev.Payload["text_sha256"] == nil {
				t.Errorf("assistant text not digested: %+v", ev.Payload)
			}
			output = true
		case "run.result":
			result = true
		case "run.tool_use":
			if ev.Payload["name"] == "command" && ev.Payload["command_sha256"] == nil {
				t.Errorf("command not digested: %+v", ev.Payload)
			}
			tool = true
		}
	}
	if !output || !result || !tool {
		t.Fatalf("missing normalized events: output=%v result=%v tool=%v", output, result, tool)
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
	for _, ev := range events {
		if ev.Type == host.EventRunOutput && ev.Payload["text"] == "hello from codex" {
			found = true
		}
	}
	if !found {
		t.Fatal("small raw payload did not retain text")
	}
	big := policyHost(t, host.PayloadPolicy{Content: host.ContentRaw, MaxPayloadBytes: 1024}, host.DeliveryPolicy{}, "big-message")
	_, stream, err = big.Start(stubSpec(t))
	if err != nil {
		t.Fatal(err)
	}
	events = hosttest.Collect(t, stream)
	found = false
	for _, ev := range events {
		if ev.Type == host.EventRunOutput {
			found = true
			if _, present := ev.Payload["text"]; present {
				t.Fatalf("oversized raw payload retained text: %v", ev.Payload)
			}
			if ev.Payload["text_bytes"] != 6000 || ev.Payload["text_sha256"] == nil {
				t.Fatalf("oversized raw payload not downgraded to digest: %v", ev.Payload)
			}
		}
	}
	if !found {
		t.Fatal("missing run.output")
	}
}

func TestOversizedLineAndFailureScenarios(t *testing.T) {
	oversize := stubHost(t, "oversize")
	_, stream, err := oversize.Start(stubSpec(t))
	if err != nil {
		t.Fatal(err)
	}
	events := hosttest.Collect(t, stream)
	var tooLong, result bool
	for _, ev := range events {
		if ev.Type == host.EventHostOpaque && ev.Payload["native_type"] == "__line_too_long__" {
			tooLong = true
		}
		if ev.Type == "run.result" && ev.Payload["subtype"] == "turn.completed" {
			result = true
		}
	}
	if !tooLong || !result || events[len(events)-1].Payload["result"] != "success" {
		t.Fatalf("oversize events = %+v", events)
	}

	failure := stubHost(t, "failure")
	_, stream, err = failure.Start(stubSpec(t))
	if err != nil {
		t.Fatal(err)
	}
	events = hosttest.Collect(t, stream)
	last := events[len(events)-1]
	if last.Payload["outcome"] != host.OutcomeFailed || last.Payload["exit_code"] != 1 ||
		last.Payload["result"] != "error" || last.Payload["session_id"] != "thread-stub-1" {
		t.Fatalf("failure terminal = %+v", last)
	}
}

func TestResultStateSeparateFromExit(t *testing.T) {
	for scenario, want := range map[string]string{
		"error-exit0":      "error",
		"missing-result":   "missing",
		"duplicate-result": "duplicate",
	} {
		t.Run(scenario, func(t *testing.T) {
			h := stubHost(t, scenario)
			_, stream, err := h.Start(stubSpec(t))
			if err != nil {
				t.Fatal(err)
			}
			events := hosttest.Collect(t, stream)
			last := events[len(events)-1]
			if last.Payload["outcome"] != host.OutcomeExited || last.Payload["exit_code"] != 0 || last.Payload["result"] != want {
				t.Fatalf("terminal = %+v, want result %s", last, want)
			}
		})
	}
}

func TestStopEscalatesAndKillsProcessGroup(t *testing.T) {
	h := stubHost(t, "hang")
	handle, stream, err := h.Start(stubSpec(t))
	if err != nil {
		t.Fatal(err)
	}
	if first := <-stream; first.Type != host.EventRunStarted {
		t.Fatalf("first = %q", first.Type)
	}
	select {
	case ev := <-stream:
		if ev.Type != "session.started" {
			t.Fatalf("second = %q, want session.started", ev.Type)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("stub did not start")
	}
	stopped := make(chan error, 1)
	start := time.Now()
	go func() { stopped <- h.Stop(handle) }()
	events := hosttest.Collect(t, stream)
	if err := <-stopped; err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("Stop took %v", elapsed)
	}
	last := events[len(events)-1]
	if last.Type != host.EventRunTerminated || last.Payload["outcome"] != host.OutcomeCancelled ||
		last.Payload["cancelled"] != true || last.Payload["signal"] != 9 {
		t.Fatalf("terminal = %+v", last)
	}
	if err := h.Stop(handle); err != nil {
		t.Fatalf("idempotent Stop: %v", err)
	}

	pidfile := filepath.Join(t.TempDir(), "child.pid")
	hc := stubHost(t, "hang-child", "ORCH_CODEX_STUB_PIDFILE="+pidfile)
	spec := stubSpec(t)
	spec.AssignmentID = "A-CHILD"
	handle, stream, err = hc.Start(spec)
	if err != nil {
		t.Fatal(err)
	}
	<-stream // run.started
	<-stream // session.started
	deadline := time.Now().Add(3 * time.Second)
	var pid int
	for {
		data, err := os.ReadFile(pidfile)
		if err == nil {
			pid, _ = strconv.Atoi(strings.TrimSpace(string(data)))
			if pid > 0 {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("child pidfile not written")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := hc.Stop(handle); err != nil {
		t.Fatalf("Stop hang-child: %v", err)
	}
	hosttest.Collect(t, stream)
	deadline = time.Now().Add(2 * time.Second)
	for processAliveOrZombie(pid) {
		if time.Now().After(deadline) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("child %d survived stop", pid)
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
	if time.Since(start) > 5*time.Second {
		t.Fatalf("deadline took %v", time.Since(start))
	}
	last := events[len(events)-1]
	// The deadline includes process startup. The stub ignores TERM only
	// once initialized, before it announces the session.
	started := false
	for _, event := range events {
		if event.Type == "session.started" {
			started = true
		}
	}
	sig := last.Payload["signal"]
	if last.Type != host.EventRunTerminated || last.Payload["outcome"] != host.OutcomeTimedOut ||
		last.Payload["timed_out"] != true || last.Payload["cancelled"] != false ||
		(sig != int(syscall.SIGKILL) && (started || sig != int(syscall.SIGTERM))) {
		t.Fatalf("terminal = %+v", last)
	}
}

func TestStopDoesNotWaitForConsumerDrain(t *testing.T) {
	ready := filepath.Join(t.TempDir(), "ready")
	h := stubHost(t, "storm", "ORCH_CODEX_STUB_READYFILE="+ready)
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
		time.Sleep(20 * time.Millisecond)
	}
	stopped := make(chan error, 1)
	go func() { stopped <- h.Stop(handle) }()
	select {
	case err := <-stopped:
		if err != nil {
			t.Fatalf("Stop: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Stop blocked on an undrained stream")
	}
	events := hosttest.Collect(t, stream)
	if len(events) == 0 || events[len(events)-1].Type != host.EventRunTerminated {
		t.Fatalf("events = %+v", events)
	}
}

func TestSpoolOverflowCountsDropsAndKeepsTerminal(t *testing.T) {
	h := policyHost(t, host.PayloadPolicy{}, host.DeliveryPolicy{MaxQueuedEvents: 4, MaxSpoolBytes: 4096}, "storm")
	handle, stream, err := h.Start(stubSpec(t))
	if err != nil {
		t.Fatal(err)
	}
	// Do not drain yet: let the storm overflow the queue and spool so drops
	// are counted before Stop seals the stream.
	time.Sleep(300 * time.Millisecond)
	start := time.Now()
	if err := h.Stop(handle); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatalf("Stop took %v", time.Since(start))
	}
	events := hosttest.Collect(t, stream)
	last := events[len(events)-1]
	if last.Type != host.EventRunTerminated || last.Payload["outcome"] != host.OutcomeCancelled {
		t.Fatalf("last = %+v", last)
	}
	dropped := numeric(last.Payload["events_dropped"])
	if dropped == 0 {
		t.Fatalf("terminal missing events_dropped: %+v", last.Payload)
	}
	if len(events) >= 500 {
		t.Fatalf("delivered %d events; drops were not enforced", len(events))
	}
}

func numeric(v any) int64 {
	switch n := v.(type) {
	case int:
		return int64(n)
	case int64:
		return n
	case float64:
		return int64(n)
	}
	return 0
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
	if handle.RunID != "M-001-run-2" || handle.Attempt != 2 || handle.Host != codex.HostName ||
		handle.NativeSessionID != "thread-stub-1" || handle.PID <= 0 || handle.ProcessIdentity == "" {
		t.Fatalf("handle = %+v", handle)
	}
	events := hosttest.Collect(t, stream)
	if events[0].Type != host.EventRunStarted || events[0].Payload["resumed_from_session_id"] != "thread-stub-1" {
		t.Fatalf("started = %+v", events[0])
	}
	last := events[len(events)-1]
	if last.Type != host.EventRunTerminated || last.Payload["outcome"] != host.OutcomeExited ||
		last.Payload["result"] != "success" || last.Payload["session_id"] != "thread-stub-1" {
		t.Fatalf("terminal = %+v", last)
	}
	if err := h.Stop(handle); err != nil {
		t.Fatalf("Stop resumed: %v", err)
	}

	failing := stubHost(t, "failure")
	spec.RunID = "resume-fail-1"
	_, stream, err = failing.Resume(spec)
	if err != nil {
		t.Fatal(err)
	}
	events = hosttest.Collect(t, stream)
	last = events[len(events)-1]
	if last.Payload["outcome"] != host.OutcomeFailed || last.Payload["exit_code"] != 1 || last.Payload["result"] != "error" {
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
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			candidate := stubResumeSpec(t)
			mutate(&candidate)
			handle, stream, err := valid.Resume(candidate)
			if !errors.Is(err, host.ErrInvalidSpec) || handle != (host.RunHandle{}) || stream != nil {
				t.Fatalf("Resume = handle %+v stream %v err %v", handle, stream, err)
			}
		})
	}
}

func TestProbeEnvSeparationAndConfigValidation(t *testing.T) {
	h := codex.New(codex.Options{
		Path:          os.Args[0],
		Env:           []string{"ORCH_CODEX_STUB=1", "ORCH_CODEX_STUB_PROBE_LEAK=topsecret"},
		ProbeEnv:      []string{"ORCH_CODEX_STUB=1"},
		IsolationPath: stubIsolation(t),
	})
	caps := h.Probe()
	if caps.Version != "codex-cli 0.176.0-stub" || caps.Launch != host.Advisory || caps.EventStream != host.Advisory {
		t.Fatalf("probe = %+v", caps)
	}
	invalid := codex.New(codex.Options{Path: os.Args[0], Env: []string{"NOT_AN_ENTRY"}})
	if caps := invalid.Probe(); caps.Version != "" || caps.Launch != host.Unsupported {
		t.Fatalf("invalid config probe = %+v", caps)
	}
	if _, _, err := invalid.Start(stubSpec(t)); !errors.Is(err, host.ErrInvalidSpec) {
		t.Fatalf("invalid config Start err = %v", err)
	}
	badPolicy := codex.New(codex.Options{Path: os.Args[0], Payload: host.PayloadPolicy{Content: "raw-everything"}})
	if caps := badPolicy.Probe(); caps.Version != "" || caps.Launch != host.Unsupported {
		t.Fatalf("invalid payload policy probe = %+v", caps)
	}
	badDelivery := codex.New(codex.Options{Path: os.Args[0], Delivery: host.DeliveryPolicy{MaxSpoolBytes: 1}})
	if caps := badDelivery.Probe(); caps.Version != "" || caps.Launch != host.Unsupported {
		t.Fatalf("invalid delivery policy probe = %+v", caps)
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
	text := string(data)
	idx := strings.LastIndexByte(text, ')')
	if idx < 0 || idx+2 >= len(text) {
		return false
	}
	state := text[idx+2]
	return state != 'Z' && state != 'X'
}

func TestLocalSessionResume(t *testing.T) {
	h := stubHost(t, "local-resume")
	launch := stubSpec(t)
	launch.RunID = "first"
	_, stream, err := h.Start(launch)
	if err != nil {
		t.Fatal(err)
	}
	events := hosttest.Collect(t, stream)
	if events[len(events)-1].Payload["result"] != "success" {
		t.Fatal("launch failed")
	}
	resume := stubResumeSpec(t)
	resume.Workspace = launch.Workspace
	resume.RunID = "second"
	wrong := resume
	wrong.MissionID = "other"
	if _, _, err := h.Resume(wrong); err == nil {
		t.Fatal("accepted cross-mission resume")
	}
	_, stream, err = h.Resume(resume)
	if err != nil {
		t.Fatal(err)
	}
	events = hosttest.Collect(t, stream)
	if events[len(events)-1].Payload["result"] != "success" {
		t.Fatal("resume lost local session")
	}
	resume.RunID = "third"
	if _, _, err := h.Resume(resume); err == nil {
		t.Fatal("replayed consumed rollout")
	}
}

func TestRollingResume(t *testing.T) {
	h := stubHost(t, "local-resume", "TEST_ROLLING=1")
	launch := stubSpec(t)
	launch.RunID = "first"
	_, stream, e := h.Start(launch)
	if e != nil {
		t.Fatal(e)
	}
	hosttest.Collect(t, stream)
	resume := stubResumeSpec(t)
	resume.Workspace = launch.Workspace
	for _, id := range []string{"second", "third"} {
		resume.RunID = id
		_, stream, e = h.Resume(resume)
		if e != nil {
			t.Fatal(id, e)
		}
		events := hosttest.Collect(t, stream)
		if events[len(events)-1].Payload["result"] != "success" {
			t.Fatal(id)
		}
	}
	h.ForgetRollout()
	resume.RunID = "fourth"
	if _, _, err := h.Resume(resume); err == nil {
		t.Fatal("forgotten session")
	}
}

func TestManagedArgs(t *testing.T) {
	h := stubHost(t, "success", "TEST_MANAGED_ARGS=1")
	spec := stubSpec(t)
	spec.Model = "fixture-model"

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

	_, stream, err = h.Resume(resume)
	if err != nil {
		t.Fatal(err)
	}
	events = hosttest.Collect(t, stream)
	if last := events[len(events)-1]; last.Payload["result"] != "success" {
		t.Fatal(last)
	}
	spec.MaxCostNUSD = 1
	if _, _, err = h.Start(spec); err == nil {
		t.Fatal("unsupported ceiling")
	}
	spec.MaxCostNUSD = 0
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
