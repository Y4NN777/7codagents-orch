// Package codex adapts the Codex CLI to the host port. It runs non-interactive
// JSONL mode with the prompt on stdin, parses known records into normalized
// events, preserves unknown records opaquely and supervises the child process
// group. Native launches and resumes require a non-zero future deadline and a
// verified bubblewrap-style isolation boundary; failures are fail-closed with
// host.ErrIsolationUnavailable. See docs/verification/P0.4-codex-live.md
// for the scope and limits of the opt-in two-turn smoke.
package codex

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
	"github.com/Y4NN777/7codagents-orch/internal/host/isolation"
)

const (
	// HostName is the adapter name reported by Probe and run handles.
	HostName             = "codex"
	eventSource          = "host.codex"
	defaultGracePeriod   = 5 * time.Second
	defaultProbeTimeout  = 5 * time.Second
	probeWaitDelay       = 500 * time.Millisecond
	defaultDrainAfterEnd = 2 * time.Second
	killReapTimeout      = time.Second
	maxStreamLine        = 1 << 20
	maxCompletedRuns     = 1024
)

var errProcessNotReaped = errors.New("codex: process not reaped")

// Options configures an adapter. The zero value runs "codex" from PATH with a
// 5 s stop grace period and the invoking clock.
type Options struct {
	// Path is the Codex executable; empty means "codex".
	Path string
	// Env holds extra environment entries for launches, appended to the
	// minimal environment (PATH, HOME, TMPDIR, LANG, TZ). Use it for explicit
	// credentials or CODEX_HOME; entries are never logged.
	Env []string
	// ProbeEnv holds extra environment entries for `--version` only. It is
	// separate from Env so launch credentials are not exposed to a probe.
	ProbeEnv []string
	// IsolationPath selects the isolation boundary launcher used for native
	// launches. Empty means bubblewrap ("bwrap") from PATH. Starts and resumes
	// fail closed with host.ErrIsolationUnavailable when the boundary is
	// missing or its unprivileged probe fails.
	IsolationPath string
	// StateSource is the Codex home directory whose regular files (for
	// example auth.json and config.toml) are copied into a fresh disposable
	// per-run state directory. Empty starts from an empty state directory;
	// the adapter never reads ~/.codex implicitly. Symlinks and special files
	// are skipped, never followed or copied.
	StateSource string
	// StateRoot is the parent directory for disposable per-run state
	// directories. Empty uses os.TempDir(). Every launch or resume receives
	// a new mode-0700 directory, bind-mounted writable under the boundary as
	// HOME and CODEX_HOME, and removed after the run is reaped. By default state is not
	// retained between runs, so Codex native session resume cannot rely on
	// local state kept here.
	StateRoot string
	// SingleResume retains one bounded rollout in memory until consumed by a
	// matching resume. Use only for a short-lived, single-mission adapter.
	SingleResume bool
	// RollingResume renews the one in-memory rollout on each successful
	// matching turn. Use a dedicated sequential host and call ForgetRollout.
	RollingResume bool
	// Grace is the delay between SIGTERM and SIGKILL when stopping a run.
	Grace time.Duration
	// Clock supplies event timestamps; nil uses time.Now in UTC.
	Clock func() time.Time
	// Payload bounds and filters payloads before delivery. The zero value
	// digests content fields (no native text retained) with a 64 KiB cap.
	Payload host.PayloadPolicy
	// Delivery bounds the in-memory event queue and disk spool. The zero
	// value keeps 64 events in memory and spills up to 8 MiB to an unlinked
	// temporary file.
	Delivery host.DeliveryPolicy
}

type completedRun struct {
	attempt int
	err     error
}

// Host is a Codex adapter. It may be used concurrently.
type Host struct {
	path          string
	grace         time.Duration
	clock         func() time.Time
	env           []string
	probeEnv      []string
	isolationPath string
	stateSource   string
	stateRoot     string
	singleResume  bool
	rollingResume bool
	pending       *rollout
	payload       host.PayloadPolicy
	delivery      host.DeliveryPolicy
	configErr     error

	mu             sync.Mutex
	runSeq         int
	runs           map[string]*run
	completed      map[string]completedRun
	completedOrder []string
}

// New returns an adapter configured by opts. Invalid configuration is reported
// by Probe as unsupported capabilities and by Start/Resume as an error; it
// never falls back to another mode.
func New(opts Options) *Host {
	h := &Host{
		path:          opts.Path,
		grace:         opts.Grace,
		clock:         opts.Clock,
		isolationPath: opts.IsolationPath,
		stateSource:   opts.StateSource,
		singleResume:  opts.SingleResume || opts.RollingResume,
		rollingResume: opts.RollingResume,
		runs:          make(map[string]*run),
		completed:     make(map[string]completedRun),
	}
	if h.path == "" {
		h.path = "codex"
	}
	if h.grace <= 0 {
		h.grace = defaultGracePeriod
	}
	if h.clock == nil {
		h.clock = func() time.Time { return time.Now().UTC() }
	}
	if err := validEnv(opts.Env); err != nil && h.configErr == nil {
		h.configErr = err
	}
	if err := validEnv(opts.ProbeEnv); err != nil && h.configErr == nil {
		h.configErr = err
	}
	if err := opts.Payload.Validate(); err != nil && h.configErr == nil {
		h.configErr = err
	}
	if err := opts.Delivery.Validate(); err != nil && h.configErr == nil {
		h.configErr = err
	}
	if err := isolation.ValidPath(opts.IsolationPath); err != nil && h.configErr == nil {
		h.configErr = fmt.Errorf("%w: isolation path: %v", host.ErrInvalidSpec, err)
	}
	if err := validStateSource(opts.StateSource); err != nil && h.configErr == nil {
		h.configErr = err
	}
	stateRoot := opts.StateRoot
	if stateRoot == "" {
		stateRoot = os.TempDir()
	}
	if strings.ContainsAny(stateRoot, "\x00\r\n") {
		if h.configErr == nil {
			h.configErr = fmt.Errorf("%w: state root path contains control characters", host.ErrInvalidSpec)
		}
	} else if abs, err := filepath.Abs(stateRoot); err != nil {
		if h.configErr == nil {
			h.configErr = fmt.Errorf("%w: state root path: %v", host.ErrInvalidSpec, err)
		}
	} else {
		h.stateRoot = abs
	}
	h.payload = opts.Payload.Normalize()
	h.delivery = opts.Delivery.Normalize()
	h.env = buildEnv(opts.Env)
	h.probeEnv = buildEnv(opts.ProbeEnv)
	return h
}

func validEnv(entries []string) error {
	for i, entry := range entries {
		key, _, ok := strings.Cut(entry, "=")
		if !ok || key == "" {
			return fmt.Errorf("%w: invalid environment entry at position %d", host.ErrInvalidSpec, i)
		}
	}
	return nil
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

const (
	stateDirPattern    = "orch-codex-home-"
	maxStateFileBytes  = 1 << 20
	maxStateTotalBytes = 8 << 20
)

func validStateSource(path string) error {
	if path == "" {
		return nil
	}
	if strings.ContainsAny(path, "\x00\r\n") {
		return fmt.Errorf("%w: state source path contains control characters", host.ErrInvalidSpec)
	}
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("%w: state source is not an accessible directory", host.ErrInvalidSpec)
	}
	return nil
}

// Preflight performs the local checks required before a live Codex launch:
// a configured state source, a writable disposable state root that can hold
// the copied source, and a verified isolation boundary. It never contacts a
// provider and never exposes credential values.
func (h *Host) Preflight() error {
	if h.configErr != nil {
		return h.configErr
	}
	if h.stateSource == "" {
		return fmt.Errorf("%w: codex state source is not configured (set ORCH_CODEX_HOME or authenticate Codex)", host.ErrInvalidSpec)
	}
	if _, err := h.isolationBoundary(); err != nil {
		return err
	}
	dir, err := h.prepareStateDir("")
	if err != nil {
		return err
	}
	if err := cleanupStateDir(dir); err != nil {
		return fmt.Errorf("codex: remove preflight state directory: %w", err)
	}
	return nil
}

// prepareStateDir creates a fresh disposable Codex home and copies the
// configured source tree into it. On error nothing is left behind. The
// caller owns cleanup of the returned directory. Paths are resolved through
// symlinks before creating anything so a state root alias cannot land inside
// the workspace or expose copied credentials there.
func (h *Host) prepareStateDir(workspace string) (string, error) {
	root := h.stateRoot
	if root == "" {
		root = os.TempDir()
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("%w: state root: %v", host.ErrInvalidSpec, err)
	}
	rootAbs = filepath.Clean(rootAbs)
	if rootAbs == string(filepath.Separator) {
		return "", fmt.Errorf("%w: state root must not be the filesystem root", host.ErrInvalidSpec)
	}
	wsReal := ""
	if workspace != "" {
		wsAbs, err := filepath.Abs(workspace)
		if err != nil {
			return "", fmt.Errorf("%w: workspace: %v", host.ErrInvalidSpec, err)
		}
		wsAbs = filepath.Clean(wsAbs)
		wsReal, err = filepath.EvalSymlinks(wsAbs)
		if err != nil {
			return "", fmt.Errorf("%w: workspace: %v", host.ErrInvalidSpec, err)
		}
		wsReal = filepath.Clean(wsReal)
		if sameOrWithin(wsAbs, rootAbs) {
			return "", fmt.Errorf("%w: codex state root is inside the workspace", host.ErrInvalidSpec)
		}
		rootReal, err := resolvePath(rootAbs)
		if err != nil {
			return "", fmt.Errorf("%w: state root: %v", host.ErrInvalidSpec, err)
		}
		if rootReal == string(filepath.Separator) || sameOrWithin(wsReal, rootReal) {
			return "", fmt.Errorf("%w: codex state root resolves inside the workspace", host.ErrInvalidSpec)
		}
	}
	if err := os.MkdirAll(rootAbs, 0o700); err != nil {
		return "", fmt.Errorf("codex: state root: %w", err)
	}
	info, err := os.Stat(rootAbs)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("codex: state root %q is not a directory", rootAbs)
	}
	rootReal, err := filepath.EvalSymlinks(rootAbs)
	if err != nil {
		return "", fmt.Errorf("codex: state root: %w", err)
	}
	rootReal = filepath.Clean(rootReal)
	if rootReal == string(filepath.Separator) || (wsReal != "" && sameOrWithin(wsReal, rootReal)) {
		return "", fmt.Errorf("%w: codex state root resolves inside the workspace or to the filesystem root", host.ErrInvalidSpec)
	}
	dir, err := os.MkdirTemp(rootReal, stateDirPattern)
	if err != nil {
		return "", fmt.Errorf("codex: state directory: %w", err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = cleanupStateDir(dir)
		}
	}()
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", fmt.Errorf("codex: state directory permissions: %w", err)
	}
	if h.stateSource != "" {
		if err := copyStateTree(h.stateSource, dir); err != nil {
			return "", fmt.Errorf("codex: copy state source: %w", err)
		}
	}
	if workspace != "" {
		if err := isolation.ValidateWritable(workspace, []string{dir}); err != nil {
			return "", fmt.Errorf("%w: codex disposable state: %v", host.ErrInvalidSpec, err)
		}
	}
	cleanup = false
	return dir, nil
}

func sameOrWithin(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil || rel == ".." {
		return false
	}
	return !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// resolvePath resolves symlinks in the longest existing prefix of path and
// appends the not-yet-existing suffix. It lets callers detect an alias that
// would create a directory inside another path before creating anything.
func resolvePath(path string) (string, error) {
	cur := filepath.Clean(path)
	var suffix []string
	for {
		real, err := filepath.EvalSymlinks(cur)
		if err == nil {
			parts := append([]string{real}, suffix...)
			for i, j := 1, len(parts)-1; i < j; i, j = i+1, j-1 {
				parts[i], parts[j] = parts[j], parts[i]
			}
			return filepath.Clean(filepath.Join(parts...)), nil
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", err
		}
		suffix = append(suffix, filepath.Base(cur))
		cur = parent
	}
}

// cleanupStateDir removes a disposable state directory even when the child
// left unreadable subdirectories behind, so copied credentials are not
// retained in a parked temporary tree.
func cleanupStateDir(path string) error {
	if path == "" {
		return nil
	}
	_ = filepath.WalkDir(path, func(p string, d os.DirEntry, err error) error {
		if d != nil && d.IsDir() {
			_ = os.Chmod(p, 0o700)
		}
		return nil
	})
	return os.RemoveAll(path)
}

// copyStateTree copies regular files and directories from src into the
// fresh dst. Symlinks and special files are skipped so a source entry cannot
// redirect the copy outside the source or into another host location.
func copyStateTree(src, dst string) error {
	total := int64(0)
	var walk func(rel string) error
	walk = func(rel string) error {
		entries, err := os.ReadDir(filepath.Join(src, rel))
		if err != nil {
			return err
		}
		for _, entry := range entries {
			childRel := filepath.Join(rel, entry.Name())
			info, err := os.Lstat(filepath.Join(src, childRel))
			if err != nil {
				return err
			}
			switch {
			case info.Mode()&os.ModeSymlink != 0:
				continue
			case info.IsDir():
				if err := os.MkdirAll(filepath.Join(dst, childRel), 0o700); err != nil {
					return err
				}
				if err := walk(childRel); err != nil {
					return err
				}
			case info.Mode().IsRegular():
				if info.Size() > maxStateFileBytes || total+info.Size() > maxStateTotalBytes {
					continue
				}
				if err := copyStateFile(filepath.Join(src, childRel), filepath.Join(dst, childRel), info.Size()); err != nil {
					return err
				}
				total += info.Size()
			}
		}
		return nil
	}
	return walk(".")
}

func copyStateFile(src, dst string, size int64) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	written, copyErr := io.Copy(out, io.LimitReader(in, size))
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(dst)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(dst)
		return closeErr
	}
	if written != size {
		_ = os.Remove(dst)
		return fmt.Errorf("state file changed while copying")
	}
	return nil
}

func overrideEnv(env []string, overrides map[string]string) []string {
	out := make([]string, 0, len(env)+len(overrides))
	for _, entry := range env {
		key, _, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		if _, replaced := overrides[key]; replaced {
			continue
		}
		out = append(out, entry)
	}
	for key, value := range overrides {
		out = append(out, key+"="+value)
	}
	sort.Strings(out)
	return out
}

// Probe runs `codex --version` with a bounded timeout. Missing binaries,
// invalid configuration or an unavailable isolation boundary yield unsupported
// capabilities rather than an error. Launch, resume and event-stream are
// advisory because only --version and deterministic stub conformance exist;
// stop reports the local process-group control actually implemented.
func (h *Host) Probe() host.Capabilities {
	caps := host.Capabilities{
		Host:        HostName,
		Launch:      host.Unsupported,
		Resume:      host.Unsupported,
		Stop:        host.Unsupported,
		EventStream: host.Unsupported,
	}
	if h.configErr != nil {
		caps.Detail = h.configErr.Error()
		return caps
	}
	ctx, cancel := context.WithTimeout(context.Background(), defaultProbeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, h.path, "--version")
	cmd.Env = h.probeEnv
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = probeWaitDelay
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		return cmd.Process.Kill()
	}
	out, err := cmd.Output()
	pid := 0
	if cmd.Process != nil {
		pid = cmd.Process.Pid
		// Clean up descendants left in the probe's process group.
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}
	_ = err // ErrWaitDelay still leaves the captured version usable.
	version := firstLine(out)
	if version == "" {
		if err != nil {
			caps.Detail = fmt.Sprintf("version probe failed: %v", err)
		} else {
			caps.Detail = "version probe returned no version"
		}
		return caps
	}
	caps.Version = version
	if _, err := h.isolationBoundary(); err != nil {
		// Report the CLI version but do not claim launch, stream or stop
		// support when native execution cannot cross a verified boundary.
		caps.Detail = err.Error()
		return caps
	}
	caps.Launch = host.Advisory
	caps.Resume = host.Advisory
	caps.EventStream = host.Advisory
	caps.Stop = host.Enforced
	return caps
}

func (h *Host) isolationBoundary() (string, error) {
	return isolation.Resolve(h.isolationPath, buildEnv(nil))
}

func firstLine(out []byte) string {
	for _, line := range strings.Split(string(out), "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// Start launches one non-interactive Codex turn in spec.Workspace. The prompt
// is written to stdin; argv and fake scenarios are rejected. The fixed argv is
// limited to the non-interactive JSON event stream, workspace-write sandbox
// selection and stdin prompt marker.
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
		return host.RunHandle{}, nil, fmt.Errorf("%w: native Codex runs accept neither argv nor a fake scenario", host.ErrInvalidSpec)
	}
	if err := validDeadline(spec.Deadline); err != nil {
		return host.RunHandle{}, nil, err
	}
	if err := validAttempt(spec.Attempt); err != nil {
		return host.RunHandle{}, nil, err
	}
	workspace, err := workspaceDir(spec.Workspace)
	if err != nil {
		return host.RunHandle{}, nil, err
	}
	argv := []string{"exec", "--json", "--sandbox", "workspace-write", "--skip-git-repo-check"}
	argv, err = managedArgs(argv, spec.Model, spec.MaxCostNUSD)
	if err != nil {
		return host.RunHandle{}, nil, err
	}
	argv = append(argv, "-")
	return h.startRun(runRequest{
		register:     spec.RegisterProcess,
		missionID:    spec.MissionID,
		assignmentID: spec.AssignmentID,
		workspace:    workspace,
		prompt:       spec.Prompt,
		argv:         argv,
		runID:        spec.RunID,
		attempt:      spec.Attempt,
		deadline:     spec.Deadline,
	})
}

// Resume continues a recorded Codex session in a new supervised run. The
// native session ID is required and passed to `codex exec resume`; missing or
// malformed specs are refused with ErrInvalidSpec rather than starting fresh.
// SingleResume requires a matching local rollout from the preceding launch.
func (h *Host) Resume(spec host.ResumeSpec) (host.RunHandle, <-chan host.Event, error) {
	if h.configErr != nil {
		return host.RunHandle{}, nil, h.configErr
	}
	if spec.RunID == "" {
		return host.RunHandle{}, nil, fmt.Errorf("%w: resume requires a controller run_id", host.ErrInvalidSpec)
	}
	if spec.MissionID == "" || spec.AssignmentID == "" {
		return host.RunHandle{}, nil, fmt.Errorf("%w: mission_id and assignment_id are required", host.ErrInvalidSpec)
	}
	if strings.TrimSpace(spec.Prompt) == "" {
		return host.RunHandle{}, nil, fmt.Errorf("%w: prompt is required", host.ErrInvalidSpec)
	}
	if !validSessionID(spec.NativeSessionID) {
		return host.RunHandle{}, nil, fmt.Errorf("%w: resume requires a valid native_session_id", host.ErrInvalidSpec)
	}
	if err := validDeadline(spec.Deadline); err != nil {
		return host.RunHandle{}, nil, err
	}
	if err := validAttempt(spec.Attempt); err != nil {
		return host.RunHandle{}, nil, err
	}
	workspace, err := workspaceDir(spec.Workspace)
	if err != nil {
		return host.RunHandle{}, nil, err
	}
	argv := []string{"exec", "resume", "--json", "--skip-git-repo-check"}
	argv, err = managedArgs(argv, spec.Model, spec.MaxCostNUSD)
	if err != nil {
		return host.RunHandle{}, nil, err
	}
	argv = append(argv, spec.NativeSessionID, "-")
	if h.rollingResume {
		argv = append([]string{"exec", "--sandbox", "workspace-write"}, argv[1:]...)
	}
	return h.startRun(runRequest{
		register:         spec.RegisterProcess,
		missionID:        spec.MissionID,
		assignmentID:     spec.AssignmentID,
		workspace:        workspace,
		prompt:           spec.Prompt,
		argv:             argv,
		runID:            spec.RunID,
		attempt:          spec.Attempt,
		deadline:         spec.Deadline,
		resumedSessionID: spec.NativeSessionID,
	})
}

type runRequest struct {
	register         func(int, string) error
	missionID        string
	assignmentID     string
	workspace        string
	prompt           string
	argv             []string
	runID            string
	attempt          int
	deadline         time.Time
	resumedSessionID string
}

func validDeadline(deadline time.Time) error {
	if deadline.IsZero() {
		return fmt.Errorf("%w: native launch requires a non-zero deadline", host.ErrInvalidSpec)
	}
	if !deadline.After(time.Now()) {
		return fmt.Errorf("%w: deadline %s has already passed", host.ErrInvalidSpec, deadline.UTC().Format(time.RFC3339Nano))
	}
	return nil
}

func validAttempt(attempt int) error {
	if attempt < 0 {
		return fmt.Errorf("%w: attempt must be positive", host.ErrInvalidSpec)
	}
	return nil
}

func validSessionID(id string) bool {
	trimmed := strings.TrimSpace(id)
	return trimmed != "" && len(trimmed) <= 256 && !strings.ContainsAny(trimmed, "\x00\r\n")
}

func workspaceDir(raw string) (string, error) {
	if raw == "" {
		return "", fmt.Errorf("%w: workspace is required", host.ErrInvalidSpec)
	}
	workspace, err := filepath.Abs(raw)
	if err != nil {
		return "", fmt.Errorf("%w: workspace: %v", host.ErrInvalidSpec, err)
	}
	info, err := os.Stat(workspace)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("%w: workspace %q is not a directory", host.ErrInvalidSpec, raw)
	}
	return workspace, nil
}

func (h *Host) startRun(req runRequest) (host.RunHandle, <-chan host.Event, error) {
	boundary, err := h.isolationBoundary()
	if err != nil {
		return host.RunHandle{}, nil, err
	}

	argv := req.argv
	workspace := req.workspace
	stateDir, err := h.prepareStateDir(workspace)
	if err != nil {
		return host.RunHandle{}, nil, err
	}
	stateOwned := true
	defer func() {
		if stateOwned {
			_ = cleanupStateDir(stateDir)
		}
	}()
	if h.singleResume && req.resumedSessionID != "" {
		if err := h.restoreRollout(req, stateDir); err != nil {
			return host.RunHandle{}, nil, err
		}
	}
	wrapped := append([]string{h.path}, argv...)
	cmd := exec.Command(boundary, isolation.ArgsWithWritable(workspace, []string{stateDir}, wrapped...)...)
	cmd.Dir = workspace
	cmd.Env = overrideEnv(h.env, map[string]string{"HOME": stateDir, "CODEX_HOME": stateDir})
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	// Explicit pipes avoid races with cmd.Wait closing descriptors. Stdin is
	// an *os.File so cmd.Wait never waits for a stdin-copy goroutine; the
	// writer is unblocked by closing stdinW when the run ends.
	stdinR, stdinW, err := os.Pipe()
	if err != nil {
		return host.RunHandle{}, nil, fmt.Errorf("codex: stdin pipe: %w", err)
	}
	cmd.Stdin = stdinR
	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		_ = stdinR.Close()
		_ = stdinW.Close()
		return host.RunHandle{}, nil, fmt.Errorf("codex: stdout pipe: %w", err)
	}
	stderrR, stderrW, err := os.Pipe()
	if err != nil {
		_ = stdinR.Close()
		_ = stdinW.Close()
		stdoutR.Close()
		stdoutW.Close()
		return host.RunHandle{}, nil, fmt.Errorf("codex: stderr pipe: %w", err)
	}
	cmd.Stdout = stdoutW
	cmd.Stderr = stderrW

	h.mu.Lock()
	attempt := req.attempt
	if attempt == 0 {
		attempt = 1
	}
	runID := req.runID
	if runID != "" {
		if _, active := h.runs[runID]; active {
			h.mu.Unlock()
			closePipes(stdinR, stdinW, stdoutR, stdoutW, stderrR, stderrW)
			return host.RunHandle{}, nil, fmt.Errorf("%w: duplicate run id %q", host.ErrInvalidSpec, runID)
		}
		if _, done := h.completed[runID]; done {
			h.mu.Unlock()
			closePipes(stdinR, stdinW, stdoutR, stdoutW, stderrR, stderrW)
			return host.RunHandle{}, nil, fmt.Errorf("%w: duplicate run id %q", host.ErrInvalidSpec, runID)
		}
	} else {
		for {
			h.runSeq++
			runID = fmt.Sprintf("codex-%03d", h.runSeq)
			if _, active := h.runs[runID]; active {
				continue
			}
			if _, done := h.completed[runID]; done {
				continue
			}
			break
		}
	}
	var identity string
	if req.register != nil {
		identity, err = isolation.StartRegistered(cmd, processIdentity, req.register)
	} else {
		err = cmd.Start()
	}
	if err != nil {
		h.mu.Unlock()
		closePipes(stdinR, stdinW, stdoutR, stdoutW, stderrR, stderrW)
		return host.RunHandle{}, nil, fmt.Errorf("codex: start: %w", err)
	}
	_ = stdinR.Close()
	stdoutW.Close()
	stderrW.Close()
	if req.register == nil {
		identity, err = processIdentity(cmd.Process.Pid)
	}
	if err != nil {
		h.mu.Unlock()
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		closePipes(stdinW, stdoutR, stderrR)
		return host.RunHandle{}, nil, err
	}
	handle := host.RunHandle{
		RunID:           runID,
		Attempt:         attempt,
		Host:            HostName,
		NativeSessionID: req.resumedSessionID,
		PID:             cmd.Process.Pid,
		ProcessIdentity: identity,
	}
	r := &run{
		h:            h,
		handle:       handle,
		pid:          cmd.Process.Pid,
		cmd:          cmd,
		stdinW:       stdinW,
		missionID:    req.missionID,
		assignmentID: req.assignmentID,
		work:         workspace,
		stateDir:     stateDir,
		specDeadline: req.deadline,
		events:       make(chan host.Event, 64),
		stopCh:       make(chan struct{}),
		done:         make(chan struct{}),
		wake:         make(chan struct{}, 1),
		sessionID:    req.resumedSessionID,
	}
	h.runs[runID] = r
	stateOwned = false
	h.mu.Unlock()

	go r.pump()
	go func() {
		_, _ = io.WriteString(stdinW, req.prompt)
		r.closeStdin()
	}()
	startedPayload := map[string]any{
		"assignment_id":    req.assignmentID,
		"workspace":        workspace,
		"argv":             argv,
		"pid":              cmd.Process.Pid,
		"process_identity": identity,
	}
	if req.resumedSessionID != "" {
		startedPayload["resumed_from_session_id"] = req.resumedSessionID
	}
	r.emit(host.EventRunStarted, startedPayload)
	go r.supervise(stdoutR, stderrR)
	return handle, r.events, nil
}

func closePipes(files ...*os.File) {
	for _, f := range files {
		_ = f.Close()
	}
}

// Stop requests termination of handle's run, escalating from SIGTERM to
// SIGKILL after the grace period, and waits until the process has been reaped.
// It does not depend on the caller draining the event stream. A stopped or
// completed run returns its termination error (normally nil); a handle whose
// run ID, attempt or host does not match returns ErrUnknownRun.
func (h *Host) Stop(handle host.RunHandle) error {
	h.mu.Lock()
	r, active := h.runs[handle.RunID]
	if active {
		if handle.Host != HostName || handle.Attempt != r.handle.Attempt {
			h.mu.Unlock()
			return fmt.Errorf("%w: %q", host.ErrUnknownRun, handle.RunID)
		}
		h.mu.Unlock()
		r.stopOnce.Do(func() { close(r.stopCh) })
		<-r.done
		return r.terminalErr
	}
	done, finished := h.completed[handle.RunID]
	h.mu.Unlock()
	if !finished || handle.Host != HostName || handle.Attempt != done.attempt {
		return fmt.Errorf("%w: %q", host.ErrUnknownRun, handle.RunID)
	}
	return done.err
}

func (h *Host) markCompleted(r *run) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.runs, r.handle.RunID)
	h.completed[r.handle.RunID] = completedRun{attempt: r.handle.Attempt, err: r.terminalErr}
	h.completedOrder = append(h.completedOrder, r.handle.RunID)
	for len(h.completedOrder) > maxCompletedRuns {
		oldest := h.completedOrder[0]
		h.completedOrder = h.completedOrder[1:]
		delete(h.completed, oldest)
	}
}

type run struct {
	h            *Host
	handle       host.RunHandle
	pid          int
	cmd          *exec.Cmd
	stdinW       *os.File
	stdinOnce    sync.Once
	missionID    string
	assignmentID string
	work         string
	stateDir     string
	specDeadline time.Time

	events      chan host.Event
	stopCh      chan struct{}
	stopOnce    sync.Once
	done        chan struct{}
	terminalErr error // written before done closes
	wake        chan struct{}

	mu          sync.Mutex
	seq         int64
	sessionID   string
	resultCount int
	resultOK    bool

	// Bounded delivery: queue holds up to Delivery.MaxQueuedEvents events;
	// overflow is serialized to an unlinked temp file up to MaxSpoolBytes.
	queue       []host.Event
	spoolPath   string
	spoolW      *os.File
	spoolR      *os.File
	spoolBuf    *bufio.Reader
	spoolCount  int
	spoolBytes  int64
	spoolFailed bool
	dropped     int64
	queueClosed bool
	sealed      bool
}

// pump is the only sender on the public event channel. Producers append to a
// bounded in-memory queue or unlinked spool under mu, so delivery order
// always equals sequence order and supervision never blocks on a slow or
// absent consumer. Excess observations beyond the spool bound are dropped and
// counted in the terminal event.
func (r *run) pump() {
	defer close(r.events)
	defer r.discardSpool()
	for {
		r.mu.Lock()
		event, ok, done := r.popLocked()
		r.mu.Unlock()
		if done {
			return
		}
		if !ok {
			<-r.wake
			continue
		}
		r.events <- event
	}
}

func (r *run) emit(typ string, payload map[string]any) {
	r.enqueue(typ, payload, false)
}

func (r *run) emitForced(typ string, payload map[string]any) {
	r.enqueue(typ, payload, true)
}

func (r *run) enqueue(typ string, payload map[string]any, force bool) {
	clean := r.h.payload.Sanitize(payload)
	r.mu.Lock()
	if r.queueClosed || (r.sealed && !force) {
		r.mu.Unlock()
		return
	}
	if force && r.dropped > 0 {
		clean["events_dropped"] = r.dropped
	}
	if force && r.spoolFailed {
		clean["spool_failed"] = true
	}
	r.seq++
	event := host.Event{
		SchemaVersion: "1",
		EventID:       fmt.Sprintf("%s-%04d", r.handle.RunID, r.seq),
		MissionID:     r.missionID,
		RunID:         r.handle.RunID,
		Attempt:       r.handle.Attempt,
		Sequence:      r.seq,
		Timestamp:     r.h.clock().UTC(),
		Source:        eventSource,
		Type:          typ,
		Payload:       clean,
	}
	accepted := r.appendLocked(event, force)
	r.mu.Unlock()
	if accepted {
		select {
		case r.wake <- struct{}{}:
		default:
		}
	}
}

// spoolReserve is headroom kept for the terminal event and its dropped-event
// counters so that a full spool still lets run.terminated be delivered.
const spoolReserve = int64(2 << 10)

// appendLocked queues event in memory or the spool. It returns true when the
// event was retained. Force is reserved for the terminal event: it may add one
// queue slot beyond the limit, or use the spool reserve, so a full queue/spool
// still terminates the stream.
func (r *run) appendLocked(event host.Event, force bool) bool {
	limit := r.h.delivery.MaxQueuedEvents
	if r.spoolW == nil {
		if force || len(r.queue) < limit {
			r.queue = append(r.queue, event)
			return true
		}
		if r.spoolFailed {
			r.dropped++
			return false
		}
		if err := r.startSpoolLocked(); err != nil {
			r.spoolFailed = true
			r.dropped++
			return false
		}
	}
	line, err := json.Marshal(event)
	if err != nil {
		if !force {
			r.dropped++
			return false
		}
		// The terminal event is retained even if its payload cannot be
		// serialized, dropping any pending spooled observations first so it
		// remains the final event.
		r.dropped += int64(r.spoolCount)
		r.closeSpoolLocked()
		r.queue = append(r.queue, event)
		return true
	}
	line = append(line, '\n')
	if force {
		// The terminal event uses the full hard spool bound, not the soft
		// bound that reserves headroom for it. If it still cannot fit (or
		// the write fails), pending spooled observations are counted as
		// dropped and the terminal event is queued instead, keeping both the
		// spool bound and the exactly-one-final-event contract.
		if r.spoolBytes+int64(len(line)) <= r.h.delivery.MaxSpoolBytes {
			if _, err := r.spoolW.Write(line); err == nil {
				r.spoolBytes += int64(len(line))
				r.spoolCount++
				return true
			}
			r.spoolFailed = true
		}
		r.dropped += int64(r.spoolCount)
		r.closeSpoolLocked()
		r.queue = append(r.queue, event)
		return true
	}
	softLimit := r.h.delivery.MaxSpoolBytes - spoolReserve
	if softLimit < 0 {
		softLimit = 0
	}
	if r.spoolBytes+int64(len(line)) > softLimit {
		r.dropped++
		return false
	}
	if _, err := r.spoolW.Write(line); err != nil {
		r.spoolFailed = true
		r.dropped++
		return false
	}
	r.spoolBytes += int64(len(line))
	r.spoolCount++
	return true
}

func (r *run) startSpoolLocked() error {
	f, err := os.CreateTemp("", "orch-host-events-*")
	if err != nil {
		return err
	}
	path := f.Name()
	reader, err := os.Open(path)
	if err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return err
	}
	// Unlink immediately: the open descriptors keep the anonymous spool
	// usable and the space is released when both are closed, even if the
	// process or a stalled consumer is abandoned.
	_ = os.Remove(path)
	r.spoolPath = path
	r.spoolW = f
	r.spoolR = reader
	r.spoolBuf = bufio.NewReaderSize(reader, 64*1024)
	softLimit := r.h.delivery.MaxSpoolBytes - spoolReserve
	if softLimit < 0 {
		softLimit = 0
	}
	for i := range r.queue {
		line, err := json.Marshal(r.queue[i])
		if err != nil {
			r.dropped += int64(len(r.queue) - i)
			break
		}
		line = append(line, '\n')
		if r.spoolBytes+int64(len(line)) > softLimit {
			r.dropped += int64(len(r.queue) - i)
			break
		}
		if _, err := r.spoolW.Write(line); err != nil {
			r.spoolFailed = true
			r.dropped += int64(len(r.queue) - i)
			break
		}
		r.spoolBytes += int64(len(line))
		r.spoolCount++
	}
	r.queue = nil
	return nil
}

// popLocked returns the next event in sequence order. done is true only when
// the queue is sealed, closed and fully drained.
func (r *run) popLocked() (host.Event, bool, bool) {
	if len(r.queue) > 0 {
		event := r.queue[0]
		r.queue[0] = host.Event{}
		r.queue = r.queue[1:]
		return event, true, false
	}
	if r.spoolCount > 0 && r.spoolBuf != nil {
		line, err := r.spoolBuf.ReadBytes('\n')
		if err == nil {
			var event host.Event
			if json.Unmarshal(line, &event) == nil {
				r.spoolCount--
				if r.spoolCount == 0 {
					r.closeSpoolLocked()
				}
				return event, true, false
			}
		}
		// A corrupt spool line or an unexpected EOF loses the remainder
		// rather than blocking delivery; count it for the terminal payload.
		r.spoolFailed = true
		r.dropped += int64(r.spoolCount)
		r.spoolCount = 0
		r.closeSpoolLocked()
	}
	if r.queueClosed {
		return host.Event{}, false, true
	}
	return host.Event{}, false, false
}

func (r *run) discardSpool() {
	r.mu.Lock()
	r.closeSpoolLocked()
	r.spoolPath = ""
	r.mu.Unlock()
}

func (r *run) closeSpoolLocked() {
	if r.spoolW != nil {
		_ = r.spoolW.Close()
	}
	if r.spoolR != nil {
		_ = r.spoolR.Close()
	}
	r.spoolW = nil
	r.spoolR = nil
	r.spoolBuf = nil
	r.spoolCount = 0
	r.spoolBytes = 0
}

func (r *run) sealEvents() {
	r.mu.Lock()
	r.sealed = true
	r.mu.Unlock()
}

func (r *run) closeQueue() {
	r.mu.Lock()
	r.sealed = true
	r.queueClosed = true
	r.mu.Unlock()
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (r *run) noteSession(id string) {
	if len(id) > 256 {
		return
	}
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

func (r *run) noteResult(ok bool) {
	r.mu.Lock()
	if r.resultCount == 0 {
		r.resultOK = ok
	} else {
		r.resultOK = false
	}
	r.resultCount++
	r.mu.Unlock()
}

func (r *run) resultStatus() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case r.resultCount == 0:
		return "missing"
	case r.resultCount > 1:
		return "duplicate"
	case r.resultOK:
		return "success"
	default:
		return "error"
	}
}

func (r *run) supervise(stdout, stderr io.ReadCloser) {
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
	if !r.specDeadline.IsZero() {
		timer = time.NewTimer(time.Until(r.specDeadline))
		deadlineCh = timer.C
		defer timer.Stop()
	}

	var (
		waitErr   error
		cancelled bool
		timedOut  bool
		reapErr   error
	)
loop:
	for {
		select {
		case waitErr = <-waitCh:
			r.killGroupOnly(syscall.SIGKILL)
			break loop
		case <-r.stopCh:
			select {
			case waitErr = <-waitCh:
				r.killGroupOnly(syscall.SIGKILL)
				break loop
			default:
			}
			cancelled = true
			waitErr, reapErr = r.terminate(waitCh)
			break loop
		case <-deadlineCh:
			select {
			case waitErr = <-waitCh:
				r.killGroupOnly(syscall.SIGKILL)
				break loop
			default:
			}
			timedOut = true
			waitErr, reapErr = r.terminate(waitCh)
			break loop
		}
	}

	if timer != nil {
		timer.Stop()
	}
	// Closing the write end unblocks a prompt writer whose pipe read end is
	// still held by an escaped descendant after the direct child exited.
	r.closeStdin()
	// Join stream readers before emitting the terminal event so it stays last.
	select {
	case <-readDone:
	case <-time.After(defaultDrainAfterEnd):
		_ = stdout.Close()
		_ = stderr.Close()
		select {
		case <-readDone:
		case <-time.After(killReapTimeout):
			r.sealEvents()
		}
	}

	// The child is reaped and its stream readers have finished; the
	// disposable Codex home is no longer needed by this run. Remove it before
	// sealing the terminal event so a completed run leaves no copied state.
	if r.h.singleResume && (r.handle.NativeSessionID == "" || r.h.rollingResume && r.session() == r.handle.NativeSessionID) && waitErr == nil && reapErr == nil && !cancelled && !timedOut && r.resultStatus() == "success" {
		r.rememberRollout()
	}
	if r.stateDir != "" {
		_ = cleanupStateDir(r.stateDir)
		r.stateDir = ""
	}
	code, signal := exitStatus(waitErr)
	outcome := host.OutcomeExited
	switch {
	case reapErr != nil:
		outcome = host.OutcomeUnknown
	case timedOut:
		outcome = host.OutcomeTimedOut
	case cancelled:
		outcome = host.OutcomeCancelled
	case waitErr != nil && signal != 0:
		outcome = host.OutcomeSignaled
	case waitErr != nil:
		outcome = host.OutcomeFailed
	}
	payload := map[string]any{
		"outcome":   outcome,
		"exit_code": code,
		"signal":    signal,
		"cancelled": cancelled,
		"timed_out": timedOut,
		"result":    r.resultStatus(),
	}
	if reapErr != nil {
		payload["reap_failed"] = true
		r.terminalErr = reapErr
	}
	if id := r.session(); id != "" {
		payload["session_id"] = id
	}
	r.emitForced(host.EventRunTerminated, payload)
	r.closeQueue()
	r.h.markCompleted(r)
	close(r.done)
}

func (r *run) closeStdin() {
	r.stdinOnce.Do(func() {
		if r.stdinW != nil {
			_ = r.stdinW.Close()
		}
	})
}

func (r *run) terminate(waitCh <-chan error) (waitErr error, reapErr error) {
	_ = syscall.Kill(-r.pid, syscall.SIGTERM)
	_ = syscall.Kill(r.pid, syscall.SIGTERM)
	select {
	case waitErr := <-waitCh:
		r.killGroupOnly(syscall.SIGKILL)
		return waitErr, nil
	case <-time.After(r.h.grace):
	}
	r.killGroupOnly(syscall.SIGKILL)
	_ = syscall.Kill(r.pid, syscall.SIGKILL)
	select {
	case waitErr := <-waitCh:
		return waitErr, nil
	case <-time.After(killReapTimeout):
		return nil, fmt.Errorf("%w: pid %d", errProcessNotReaped, r.pid)
	}
}

// killGroupOnly signals remaining members of the process group. It is used
// after the direct child has been reaped so the direct PID is never signalled
// again (a reused PID could belong to an unrelated process).
func (r *run) killGroupOnly(signal syscall.Signal) {
	_ = syscall.Kill(-r.pid, signal)
}

func (r *run) scan(reader io.ReadCloser, stream string) {
	defer reader.Close()
	buffered := bufio.NewReaderSize(reader, 64*1024)
	for {
		line, tooLong, total, err := readLine(buffered, maxStreamLine)
		if tooLong {
			r.emit(host.EventHostOpaque, map[string]any{
				"native_type": "__line_too_long__",
				"stream":      stream,
				"bytes":       total,
			})
		} else if total > 0 {
			text := string(line)
			if stream == "stderr" {
				if text != "" {
					r.emit(host.EventRunOutput, map[string]any{"stream": "stderr", "text": text})
				}
			} else if strings.TrimSpace(text) != "" {
				r.handleStdoutLine(text)
			}
		}
		if err != nil {
			if err != io.EOF {
				r.emit(host.EventHostOpaque, map[string]any{
					"native_type": "__stream_error__",
					"stream":      stream,
					"error":       err.Error(),
				})
			}
			return
		}
	}
}

// readLine reads one newline-delimited line while retaining at most limit
// bytes. Longer lines are fully consumed and reported via tooLong with their
// total byte count, so the stream remains usable for later records.
func readLine(reader *bufio.Reader, limit int) (line []byte, tooLong bool, total int, err error) {
	var buf []byte
	for {
		chunk, readErr := reader.ReadSlice('\n')
		total += len(chunk)
		if len(chunk) > 0 && !tooLong {
			if len(buf)+len(chunk) > limit {
				tooLong = true
				buf = nil
			} else {
				buf = append(buf, chunk...)
			}
		}
		switch readErr {
		case nil:
			if tooLong {
				return nil, true, total, nil
			}
			return trimLineEnding(buf), false, total, nil
		case bufio.ErrBufferFull:
			continue
		case io.EOF:
			if total == 0 {
				return nil, false, 0, io.EOF
			}
			if tooLong {
				return nil, true, total, nil
			}
			return trimLineEnding(buf), false, total, nil
		default:
			return nil, tooLong, total, readErr
		}
	}
}

func trimLineEnding(line []byte) []byte {
	if len(line) > 0 && line[len(line)-1] == '\n' {
		line = line[:len(line)-1]
	}
	if len(line) > 0 && line[len(line)-1] == '\r' {
		line = line[:len(line)-1]
	}
	return line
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
	case "thread.started":
		id := rawString(record["thread_id"])
		if id == "" {
			id = rawString(record["session_id"])
		}
		r.noteSession(id)
		payload := map[string]any{}
		if id != "" {
			payload["session_id"] = id
		}
		if model := rawString(record["model"]); model != "" {
			payload["model"] = model
		}
		r.emit("session.started", payload)
		return
	case "turn.started":
		r.emit("turn.started", map[string]any{})
		return
	case "turn.completed":
		r.noteResult(true)
		payload := map[string]any{"subtype": "turn.completed"}
		if raw, ok := record["usage"]; ok {
			var usage any
			if json.Unmarshal(raw, &usage) == nil {
				payload["usage"] = usage
			}
		}
		if id := rawString(record["thread_id"]); id != "" {
			r.noteSession(id)
			payload["session_id"] = id
		}
		r.emit("run.result", payload)
		return
	case "turn.failed":
		r.noteResult(false)
		payload := map[string]any{"subtype": "turn.failed", "is_error": true}
		if raw, ok := record["error"]; ok {
			var detail any
			if json.Unmarshal(raw, &detail) == nil {
				payload["error"] = detail
			}
		}
		if id := rawString(record["thread_id"]); id != "" {
			r.noteSession(id)
			payload["session_id"] = id
		}
		r.emit("run.result", payload)
		return
	case "item.completed":
		if r.handleItem(record["item"]) {
			return
		}
	case "error":
		payload := map[string]any{"native_type": "error"}
		if msg := rawString(record["message"]); msg != "" {
			payload["message"] = msg
		}
		r.emit(host.EventHostOpaque, payload)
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

func (r *run) handleItem(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var item struct {
		ID        string          `json:"id"`
		Type      string          `json:"type"`
		Text      string          `json:"text"`
		Message   string          `json:"message"`
		Command   string          `json:"command"`
		Status    string          `json:"status"`
		ExitCode  *int            `json:"exit_code"`
		Changes   json.RawMessage `json:"changes"`
		Server    string          `json:"server"`
		Tool      string          `json:"tool"`
		Arguments json.RawMessage `json:"arguments"`
		Query     string          `json:"query"`
	}
	if err := json.Unmarshal(raw, &item); err != nil || item.Type == "" {
		return false
	}
	switch item.Type {
	case "agent_message":
		text := item.Text
		if text == "" {
			text = item.Message
		}
		if text != "" {
			r.emit(host.EventRunOutput, map[string]any{"stream": "assistant", "text": text})
		}
		return true
	case "reasoning":
		text := item.Text
		if text == "" {
			text = item.Message
		}
		if text != "" {
			r.emit("run.reasoning", map[string]any{"text": text})
		}
		return true
	case "command_execution":
		payload := map[string]any{"name": "command"}
		if item.ID != "" {
			payload["id"] = item.ID
		}
		if item.Command != "" {
			payload["command"] = item.Command
		}
		if item.Status != "" {
			payload["status"] = item.Status
		}
		if item.ExitCode != nil {
			payload["exit_code"] = *item.ExitCode
		}
		r.emit("run.tool_use", payload)
		return true
	case "file_change":
		payload := map[string]any{"name": "file_change"}
		if item.ID != "" {
			payload["id"] = item.ID
		}
		if item.Status != "" {
			payload["status"] = item.Status
		}
		if len(item.Changes) > 0 {
			var changes any
			if json.Unmarshal(item.Changes, &changes) == nil {
				payload["input"] = changes
			}
		}
		r.emit("run.tool_use", payload)
		return true
	case "mcp_tool_call":
		payload := map[string]any{"name": "mcp"}
		if item.ID != "" {
			payload["id"] = item.ID
		}
		if item.Server != "" {
			payload["server"] = item.Server
		}
		if item.Tool != "" {
			payload["tool"] = item.Tool
		}
		if len(item.Arguments) > 0 {
			var args any
			if json.Unmarshal(item.Arguments, &args) == nil {
				payload["input"] = args
			}
		}
		r.emit("run.tool_use", payload)
		return true
	case "web_search":
		payload := map[string]any{"name": "web_search"}
		if item.ID != "" {
			payload["id"] = item.ID
		}
		if item.Query != "" {
			payload["input"] = item.Query
		}
		r.emit("run.tool_use", payload)
		return true
	}
	return false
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

func managedArgs(argv []string, model string, ceiling int64) ([]string, error) {
	if ceiling != 0 || model != "" && !host.ValidModel(model) {
		return nil, host.ErrInvalidSpec
	}
	if model != "" {
		argv = append(argv, "--model", model)
	}
	return argv, nil
}

// RegistersBeforeExec guarantees that a supplied callback must succeed
// before the native launcher can execute, for both Start and Resume.
func (*Host) RegistersBeforeExec() bool { return true }
