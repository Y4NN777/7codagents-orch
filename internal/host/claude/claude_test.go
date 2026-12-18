package claude_test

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
	"github.com/Y4NN777/7codagents-orch/internal/host/claude"
	"github.com/Y4NN777/7codagents-orch/internal/host/hosttest"
)

const (
	stubPrompt        = "do the thing"
	resultSuccessLine = `{"type":"result","subtype":"success","is_error":false,"result":"done","session_id":"sess-stub-1","total_cost_usd":0}`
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
	if !reflect.DeepEqual(args, wantArgs) {
		fmt.Fprintf(os.Stderr, "stub: unexpected argv %q\n", args)
		return 2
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
	switch os.Getenv("ORCH_CLAUDE_STUB_SCENARIO") {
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
		fmt.Println(`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"tool-1","name":"Read","input":{"path":"a.txt"}},{"type":"thinking","thinking":"hidden"}]}}`)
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

func stubHost(t *testing.T, scenario string, extraEnv ...string) *claude.Host {
	t.Helper()
	env := []string{
		"ORCH_CLAUDE_STUB=1",
		"ORCH_CLAUDE_STUB_SCENARIO=" + scenario,
		"ORCH_CLAUDE_STUB_EXPECT_PROMPT=" + stubPrompt,
	}
	env = append(env, extraEnv...)
	fixed := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	return claude.New(claude.Options{
		Path:     os.Args[0],
		Env:      env,
		ProbeEnv: []string{"ORCH_CLAUDE_STUB=1"},
		Grace:    100 * time.Millisecond,
		Clock:    func() time.Time { return fixed },
	})
}

func stubSpec(t *testing.T) host.LaunchSpec {
	t.Helper()
	return host.LaunchSpec{
		AssignmentID: "A-001",
		MissionID:    "M-001",
		Workspace:    t.TempDir(),
		Prompt:       stubPrompt,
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
	if caps.Resume != host.Unsupported {
		t.Fatalf("resume = %q, want unsupported", caps.Resume)
	}

	missing := claude.New(claude.Options{Path: filepath.Join(t.TempDir(), "no-such-claude")}).Probe()
	if missing.Version != "" || missing.Launch != host.Unsupported || missing.Stop != host.Unsupported || missing.EventStream != host.Unsupported {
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
		Path:     os.Args[0],
		Env:      []string{"ORCH_CLAUDE_STUB=1", "ORCH_CLAUDE_STUB_PROBE_LEAK=topsecret"},
		ProbeEnv: []string{"ORCH_CLAUDE_STUB=1"},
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
		Path: os.Args[0],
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
	if handle != (host.RunHandle{RunID: "run-durable-001", Attempt: 2, Host: claude.HostName}) {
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
