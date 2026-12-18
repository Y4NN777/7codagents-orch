// Package claude adapts the Claude Code CLI to the host port. It invokes the
// CLI in non-interactive stream-json mode, parses its JSONL output into
// normalized events and supervises the child process group. It is not a
// sandbox: the CLI runs with the invoking user's filesystem and network access.
package claude

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/host"
)

const (
	// HostName is the adapter name reported by Probe and run handles.
	HostName             = "claude-code"
	eventSource          = "host.claude"
	defaultPermission    = "default"
	defaultGracePeriod   = 5 * time.Second
	defaultProbeTimeout  = 5 * time.Second
	defaultDrainAfterEnd = 2 * time.Second
	killReapTimeout      = time.Second
	maxStreamLine        = 1 << 20
)

// Options configures an adapter. The zero value runs "claude" from PATH with
// permission mode "default", a 5 s stop grace period and the invoking clock.
type Options struct {
	// Path is the Claude Code executable; empty means "claude".
	Path string
	// Env holds extra environment entries appended to the minimal environment
	// (PATH, HOME, TMPDIR, LANG, TZ). Use it for explicit credentials such as
	// ANTHROPIC_API_KEY; entries are never logged.
	Env []string
	// PermissionMode is passed to --permission-mode. Allowed values are
	// "default", "acceptEdits" and "plan"; bypass modes are refused.
	PermissionMode string
	// Grace is the delay between SIGTERM and SIGKILL when stopping a run.
	Grace time.Duration
	// Clock supplies event timestamps; nil uses time.Now in UTC.
	Clock func() time.Time
}

// Host is a Claude Code adapter. It may be used concurrently.
type Host struct {
	path      string
	mode      string
	grace     time.Duration
	clock     func() time.Time
	env       []string
	configErr error

	mu     sync.Mutex
	runSeq int
	runs   map[string]*run
}

// New returns an adapter configured by opts. Invalid configuration is reported
// by Probe as unsupported capabilities and by Start as an error; it never
// falls back to another mode.
func New(opts Options) *Host {
	h := &Host{
		path:  opts.Path,
		mode:  opts.PermissionMode,
		grace: opts.Grace,
		clock: opts.Clock,
		runs:  make(map[string]*run),
	}
	if h.path == "" {
		h.path = "claude"
	}
	if h.mode == "" {
		h.mode = defaultPermission
	}
	if h.grace <= 0 {
		h.grace = defaultGracePeriod
	}
	if h.clock == nil {
		h.clock = func() time.Time { return time.Now().UTC() }
	}
	switch h.mode {
	case "default", "acceptEdits", "plan":
	default:
		h.configErr = fmt.Errorf("%w: unsupported Claude permission mode %q", host.ErrInvalidSpec, h.mode)
	}
	h.env = buildEnv(opts.Env)
	return h
}

func buildEnv(extra []string) []string {
	values := make(map[string]string, len(extra)+5)
	for _, key := range []string{"PATH", "HOME", "TMPDIR", "LANG", "TZ"} {
		if value, ok := os.LookupEnv(key); ok {
			values[key] = value
		}
	}
	for _, entry := range extra {
		key, value, ok := strings.Cut(entry, "=")
		if !ok || key == "" {
			continue
		}
		values[key] = value
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	env := make([]string, 0, len(keys))
	for _, key := range keys {
		env = append(env, key+"="+values[key])
	}
	return env
}

// Probe runs `claude --version` with a bounded timeout. Missing binaries or
// invalid configuration yield unsupported capabilities rather than an error.
// Resume is reported unsupported until resume conformance is implemented.
func (h *Host) Probe() host.Capabilities {
	caps := host.Capabilities{
		Host:        HostName,
		Launch:      host.Unsupported,
		Resume:      host.Unsupported,
		Stop:        host.Unsupported,
		EventStream: host.Unsupported,
	}
	if h.configErr != nil {
		return caps
	}
	ctx, cancel := context.WithTimeout(context.Background(), defaultProbeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, h.path, "--version")
	cmd.Env = h.env
	out, err := cmd.Output()
	if err != nil {
		return caps
	}
	version := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
	if version == "" {
		return caps
	}
	caps.Version = version
	caps.Launch = host.Enforced
	caps.Stop = host.Enforced
	caps.EventStream = host.Enforced
	return caps
}

// Start launches one non-interactive Claude Code turn in spec.Workspace. The
// prompt is written to stdin; it is never passed through a shell or included
// in events. Native argv and scenario selection are rejected for this adapter.
func (h *Host) Start(spec host.LaunchSpec) (host.RunHandle, <-chan host.Event, error) {
	if h.configErr != nil {
		return host.RunHandle{}, nil, h.configErr
	}
	if spec.MissionID == "" || spec.AssignmentID == "" {
		return host.RunHandle{}, nil, fmt.Errorf("%w: mission_id and assignment_id are required", host.ErrInvalidSpec)
	}
	if strings.TrimSpace(spec.Prompt) == "" {
		return host.RunHandle{}, nil, fmt.Errorf("%w: prompt is required", host.ErrInvalidSpec)
	}
	if len(spec.Argv) > 0 || spec.Scenario != "" {
		return host.RunHandle{}, nil, fmt.Errorf("%w: native Claude runs accept neither argv nor a fake scenario", host.ErrInvalidSpec)
	}
	if spec.Workspace == "" {
		return host.RunHandle{}, nil, fmt.Errorf("%w: workspace is required", host.ErrInvalidSpec)
	}
	workspace, err := filepath.Abs(spec.Workspace)
	if err != nil {
		return host.RunHandle{}, nil, fmt.Errorf("%w: workspace: %v", host.ErrInvalidSpec, err)
	}
	info, err := os.Stat(workspace)
	if err != nil || !info.IsDir() {
		return host.RunHandle{}, nil, fmt.Errorf("%w: workspace %q is not a directory", host.ErrInvalidSpec, spec.Workspace)
	}

	argv := []string{"-p", "--output-format", "stream-json", "--verbose", "--permission-mode", h.mode}
	cmd := exec.Command(h.path, argv...)
	cmd.Dir = workspace
	cmd.Env = h.env
	cmd.Stdin = strings.NewReader(spec.Prompt)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	// Use explicit pipes so reading the final stream lines never races
	// cmd.Wait closing the descriptors.
	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		return host.RunHandle{}, nil, fmt.Errorf("claude: stdout pipe: %w", err)
	}
	stderrR, stderrW, err := os.Pipe()
	if err != nil {
		stdoutR.Close()
		stdoutW.Close()
		return host.RunHandle{}, nil, fmt.Errorf("claude: stderr pipe: %w", err)
	}
	cmd.Stdout = stdoutW
	cmd.Stderr = stderrW
	if err := cmd.Start(); err != nil {
		stdoutR.Close()
		stdoutW.Close()
		stderrR.Close()
		stderrW.Close()
		return host.RunHandle{}, nil, fmt.Errorf("claude: start: %w", err)
	}
	stdoutW.Close()
	stderrW.Close()

	h.mu.Lock()
	h.runSeq++
	handle := host.RunHandle{
		RunID:   fmt.Sprintf("claude-%03d", h.runSeq),
		Attempt: 1,
		Host:    HostName,
	}
	r := &run{
		h:      h,
		handle: handle,
		pid:    cmd.Process.Pid,
		cmd:    cmd,
		spec:   spec,
		args:   argv,
		work:   workspace,
		events: make(chan host.Event, 64),
		stopCh: make(chan struct{}),
		done:   make(chan struct{}),
	}
	h.runs[handle.RunID] = r
	h.mu.Unlock()

	r.emit(host.EventRunStarted, map[string]any{
		"assignment_id": spec.AssignmentID,
		"workspace":     workspace,
		"argv":          argv,
	})
	go r.supervise(stdoutR, stderrR)
	return handle, r.events, nil
}

// Resume is not implemented for Claude Code yet; capabilities report it as
// unsupported so callers cannot mistake a fresh launch for a resumed session.
func (h *Host) Resume(spec host.ResumeSpec) (host.RunHandle, <-chan host.Event, error) {
	return host.RunHandle{}, nil, fmt.Errorf("%w: Claude Code resume is not implemented", host.ErrUnsupported)
}

// Stop requests termination of handle's run, escalating from SIGTERM to
// SIGKILL after the grace period, and waits until the run has terminated. It
// returns nil for a run that has already ended and ErrUnknownRun otherwise.
// Callers must keep draining the event stream while stopping.
func (h *Host) Stop(handle host.RunHandle) error {
	h.mu.Lock()
	r, ok := h.runs[handle.RunID]
	h.mu.Unlock()
	if !ok || (handle.Host != "" && handle.Host != HostName) {
		return fmt.Errorf("%w: %q", host.ErrUnknownRun, handle.RunID)
	}
	r.stopOnce.Do(func() { close(r.stopCh) })
	<-r.done
	return nil
}

type run struct {
	h      *Host
	handle host.RunHandle
	pid    int
	cmd    *exec.Cmd
	spec   host.LaunchSpec
	args   []string
	work   string

	events   chan host.Event
	stopCh   chan struct{}
	stopOnce sync.Once
	done     chan struct{}

	mu        sync.Mutex
	seq       int64
	sessionID string
}

func (r *run) emit(typ string, payload map[string]any) {
	r.mu.Lock()
	r.seq++
	event := host.Event{
		SchemaVersion: "1",
		EventID:       fmt.Sprintf("%s-%04d", r.handle.RunID, r.seq),
		MissionID:     r.spec.MissionID,
		RunID:         r.handle.RunID,
		Attempt:       r.handle.Attempt,
		Sequence:      r.seq,
		Timestamp:     r.h.clock().UTC(),
		Source:        eventSource,
		Type:          typ,
		Payload:       payload,
	}
	r.mu.Unlock()
	r.events <- event
}

func (r *run) noteSession(id string) {
	r.mu.Lock()
	if id != "" {
		r.sessionID = id
	}
	r.mu.Unlock()
}

func (r *run) session() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.sessionID
}

func (r *run) supervise(stdout, stderr io.Reader) {
	defer close(r.events)
	defer close(r.done)

	// Readers are closed by scanStream only after EOF or error. A descendant
	// that escapes the process group could hold a pipe open, so post-exit
	// draining is bounded.
	var readers sync.WaitGroup
	readers.Add(2)
	go func() { defer readers.Done(); r.scan(stdout, "stdout") }()
	go func() { defer readers.Done(); r.scan(stderr, "stderr") }()
	readDone := make(chan struct{})
	go func() { readers.Wait(); close(readDone) }()

	waitCh := make(chan error, 1)
	go func() { waitCh <- r.cmd.Wait() }()

	var timer *time.Timer
	var deadlineCh <-chan time.Time
	if !r.spec.Deadline.IsZero() {
		timer = time.NewTimer(time.Until(r.spec.Deadline))
		deadlineCh = timer.C
		defer timer.Stop()
	}

	var (
		waitErr   error
		cancelled bool
		timedOut  bool
	)
loop:
	for {
		select {
		case waitErr = <-waitCh:
			r.killGroup(syscall.SIGKILL)
			break loop
		case <-r.stopCh:
			select {
			case waitErr = <-waitCh:
				r.killGroup(syscall.SIGKILL)
				break loop
			default:
			}
			cancelled = true
			waitErr = r.terminate(waitCh)
			break loop
		case <-deadlineCh:
			select {
			case waitErr = <-waitCh:
				r.killGroup(syscall.SIGKILL)
				break loop
			default:
			}
			timedOut = true
			waitErr = r.terminate(waitCh)
			break loop
		}
	}

	if timer != nil {
		timer.Stop()
	}
	select {
	case <-readDone:
	case <-time.After(defaultDrainAfterEnd):
		if closer, ok := stdout.(io.Closer); ok {
			_ = closer.Close()
		}
		if closer, ok := stderr.(io.Closer); ok {
			_ = closer.Close()
		}
		select {
		case <-readDone:
		case <-time.After(time.Second):
		}
	}

	code, signal := exitStatus(waitErr)
	outcome := "exited"
	switch {
	case timedOut:
		outcome = "timed_out"
	case cancelled:
		outcome = "cancelled"
	case waitErr != nil && signal != 0:
		outcome = "signaled"
	case waitErr != nil:
		outcome = "failed"
	}
	payload := map[string]any{
		"outcome":   outcome,
		"exit_code": code,
		"signal":    signal,
		"cancelled": cancelled,
		"timed_out": timedOut,
	}
	if id := r.session(); id != "" {
		payload["session_id"] = id
	}
	r.emit(host.EventRunTerminated, payload)
}

func (r *run) terminate(waitCh <-chan error) error {
	_ = syscall.Kill(-r.pid, syscall.SIGTERM)
	_ = syscall.Kill(r.pid, syscall.SIGTERM)
	select {
	case waitErr := <-waitCh:
		r.killGroup(syscall.SIGKILL)
		return waitErr
	case <-time.After(r.h.grace):
	}
	r.killGroup(syscall.SIGKILL)
	select {
	case waitErr := <-waitCh:
		return waitErr
	case <-time.After(killReapTimeout):
		return fmt.Errorf("%w: pid %d", errors.New("claude: process not reaped"), r.pid)
	}
}

func (r *run) killGroup(signal syscall.Signal) {
	_ = syscall.Kill(-r.pid, signal)
	_ = syscall.Kill(r.pid, signal)
}

func (r *run) scan(reader io.Reader, stream string) {
	if closer, ok := reader.(io.Closer); ok {
		defer closer.Close()
	}
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 64*1024), maxStreamLine)
	for scanner.Scan() {
		line := scanner.Text()
		if stream == "stderr" {
			if line == "" {
				continue
			}
			r.emit(host.EventRunOutput, map[string]any{"stream": "stderr", "text": line})
			continue
		}
		if strings.TrimSpace(line) == "" {
			continue
		}
		r.handleStdoutLine(line)
	}
	if err := scanner.Err(); err != nil {
		r.emit(host.EventHostOpaque, map[string]any{
			"native_type": "__stream_error__",
			"stream":      stream,
			"error":       err.Error(),
		})
	}
}

func (r *run) handleStdoutLine(line string) {
	var record map[string]json.RawMessage
	if err := json.Unmarshal([]byte(line), &record); err != nil {
		r.emit(host.EventHostOpaque, map[string]any{
			"native_type": "__invalid_json__",
			"line":        line,
		})
		return
	}
	typ := rawString(record["type"])
	switch typ {
	case "system":
		if rawString(record["subtype"]) == "init" {
			id := rawString(record["session_id"])
			r.noteSession(id)
			payload := map[string]any{}
			if id != "" {
				payload["session_id"] = id
			}
			if model := rawString(record["model"]); model != "" {
				payload["model"] = model
			}
			if cwd := rawString(record["cwd"]); cwd != "" {
				payload["cwd"] = cwd
			}
			r.emit("session.started", payload)
			return
		}
	case "assistant":
		if r.handleAssistant(record["message"]) {
			return
		}
	case "result":
		payload := map[string]any{}
		if subtype := rawString(record["subtype"]); subtype != "" {
			payload["subtype"] = subtype
		}
		if raw, ok := record["is_error"]; ok {
			var isError bool
			if json.Unmarshal(raw, &isError) == nil {
				payload["is_error"] = isError
			}
		}
		if text := rawString(record["result"]); text != "" {
			payload["text"] = text
		}
		if id := rawString(record["session_id"]); id != "" {
			r.noteSession(id)
			payload["session_id"] = id
		}
		if raw, ok := record["total_cost_usd"]; ok {
			var cost float64
			if json.Unmarshal(raw, &cost) == nil {
				payload["total_cost_usd"] = cost
			}
		}
		r.emit("run.result", payload)
		return
	}

	// Unknown or unexpected shapes are preserved as opaque records rather than
	// discarded or reinterpreted as success.
	payload := map[string]any{"native_type": typ}
	if subtype := rawString(record["subtype"]); subtype != "" {
		payload["subtype"] = subtype
	}
	payload["raw"] = json.RawMessage(append([]byte(nil), line...))
	r.emit(host.EventHostOpaque, payload)
}

func (r *run) handleAssistant(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var message struct {
		Content []struct {
			Type  string          `json:"type"`
			Text  string          `json:"text"`
			ID    string          `json:"id"`
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		} `json:"content"`
	}
	if err := json.Unmarshal(raw, &message); err != nil || len(message.Content) == 0 {
		return false
	}
	emitted := false
	for _, block := range message.Content {
		switch block.Type {
		case "text":
			if block.Text == "" {
				continue
			}
			r.emit(host.EventRunOutput, map[string]any{"stream": "assistant", "text": block.Text})
			emitted = true
		case "tool_use":
			payload := map[string]any{"name": block.Name, "id": block.ID}
			if len(block.Input) > 0 {
				var input any
				if json.Unmarshal(block.Input, &input) == nil {
					payload["input"] = input
				}
			}
			r.emit("run.tool_use", payload)
			emitted = true
		}
	}
	return emitted
}

func rawString(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var value string
	if json.Unmarshal(raw, &value) != nil {
		return ""
	}
	return value
}

func exitStatus(waitErr error) (code, signal int) {
	if waitErr == nil {
		return 0, 0
	}
	var exitErr *exec.ExitError
	if errors.As(waitErr, &exitErr) {
		if status, ok := exitErr.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			return -1, int(status.Signal())
		}
		return exitErr.ExitCode(), 0
	}
	return -1, 0
}
