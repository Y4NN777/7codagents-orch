// Package isolation verifies and wraps native commands in a bubblewrap-style
// execution boundary. Verification runs the configured launcher against a
// harmless true executable before every use; failures are fail-closed.
package isolation

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/host"
)

const (
	// DefaultLauncher is the boundary executable resolved from PATH when no
	// explicit path is configured.
	DefaultLauncher = "bwrap"
	probeTimeout    = 2 * time.Second
	probeWait       = 500 * time.Millisecond
	// maxProbeDetail bounds launcher error text copied into diagnostics.
	maxProbeDetail = 512
)

// limitedBuffer keeps at most limit bytes while accepting all writes so a
// noisy launcher cannot block or exhaust memory during a probe.
type limitedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if remaining := b.limit - b.buf.Len(); remaining > 0 {
		if len(p) < remaining {
			remaining = len(p)
		}
		_, _ = b.buf.Write(p[:remaining])
	}
	return len(p), nil
}

// ValidPath rejects malformed explicitly configured launcher paths. Existence
// and executability are checked at resolution time.
func ValidPath(path string) error {
	if path == "" {
		return nil
	}
	if strings.ContainsAny(path, "\x00\r\n") {
		return errors.New("invalid isolation boundary path")
	}
	return nil
}

// Resolve locates the launcher, probes it with probeEnv against true, and
// returns the resolved path. Any failure wraps host.ErrIsolationUnavailable.
func Resolve(configured string, probeEnv []string) (string, error) {
	configured = strings.TrimSpace(configured)
	if configured == "" {
		configured = DefaultLauncher
	}
	path, err := exec.LookPath(configured)
	if err != nil {
		return "", fmt.Errorf("%w: boundary %q: %v", host.ErrIsolationUnavailable, configured, err)
	}
	if err := probe(path, probeEnv); err != nil {
		return "", fmt.Errorf("%w: %v", host.ErrIsolationUnavailable, err)
	}
	return path, nil
}

func probe(boundary string, probeEnv []string) error {
	truePath, err := exec.LookPath("true")
	if err != nil {
		return fmt.Errorf("boundary probe: true executable: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, boundary, Args("", truePath)...)
	cmd.Env = probeEnv
	var stderr limitedBuffer
	stderr.limit = maxProbeDetail
	cmd.Stderr = &stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = probeWait
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		return cmd.Process.Kill()
	}
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("boundary probe timed out after %s", probeTimeout)
		}
		detail := strings.Join(strings.Fields(stderr.buf.String()), " ")
		if detail != "" {
			return fmt.Errorf("boundary probe failed: %v: %s", err, detail)
		}
		return fmt.Errorf("boundary probe failed: %v", err)
	}
	return nil
}

// ValidateWritable checks directories that ArgsWithWritable will bind
// writable in addition to the workspace. Each must be an existing absolute
// directory, must not be the filesystem root (or a symlink to it), and must
// not be equal to, inside or an ancestor of the workspace after resolving
// symlinks (otherwise the bind would expose the workspace parent, overlap the
// workspace bind or expose a workspace alias).
func ValidateWritable(workspace string, extraWritable []string) error {
	wsClean := ""
	if workspace != "" {
		real, err := realDir("workspace path", workspace)
		if err != nil {
			return err
		}
		wsClean = real
	}
	for _, raw := range extraWritable {
		if raw == "" || strings.ContainsAny(raw, "\x00\r\n") {
			return errors.New("invalid writable bind path")
		}
		if !filepath.IsAbs(raw) {
			return fmt.Errorf("writable bind path %q is not absolute", raw)
		}
		clean := filepath.Clean(raw)
		if clean == string(filepath.Separator) {
			return errors.New("writable bind path must not be the filesystem root")
		}
		info, err := os.Stat(clean)
		if err != nil {
			return fmt.Errorf("writable bind path %q: %w", raw, err)
		}
		if !info.IsDir() {
			return fmt.Errorf("writable bind path %q is not a directory", raw)
		}
		real, err := filepath.EvalSymlinks(clean)
		if err != nil {
			return fmt.Errorf("writable bind path %q: %w", raw, err)
		}
		real = filepath.Clean(real)
		if real == string(filepath.Separator) {
			return errors.New("writable bind path must not resolve to the filesystem root")
		}
		if wsClean != "" && pathsOverlap(wsClean, real) {
			return fmt.Errorf("writable bind path %q overlaps workspace %q", raw, workspace)
		}
	}
	return nil
}

func realDir(label, path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("%s: %w", label, err)
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("%s %q: %w", label, path, err)
	}
	return filepath.Clean(real), nil
}

func pathsOverlap(a, b string) bool {
	return a == b || pathWithin(a, b) || pathWithin(b, a)
}

func pathWithin(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil || rel == "." || rel == ".." {
		return false
	}
	return !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// Args wraps a native command in the bubblewrap-style boundary. The workspace
// is the only writable host directory; it is bind-mounted at the same absolute
// path and the command starts there. Everything else is mounted read-only and
// a fresh /proc, /dev and /tmp are provided.
func Args(workspace string, argv ...string) []string {
	return ArgsWithWritable(workspace, nil, argv...)
}

// ArgsWithWritable is Args plus additional already validated writable
// directories bound at their same absolute paths. Callers must pass paths
// accepted by ValidateWritable; they are intended for disposable per-run
// state outside the workspace. Binds happen after the fresh /tmp mount and
// before the working directory is selected.
func ArgsWithWritable(workspace string, extraWritable []string, argv ...string) []string {
	// Order matters: the fresh /tmp must be mounted before binding the
	// workspace or state directories, otherwise a workspace under /tmp would
	// be hidden by the later tmpfs mount.
	args := []string{"--die-with-parent", "--unshare-pid", "--unshare-ipc", "--unshare-uts", "--ro-bind", "/", "/",
		"--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp"}
	workspaceBound := workspace != ""
	if workspaceBound {
		workspace = filepath.Clean(workspace)
		args = append(args, "--bind", workspace, workspace)
	}
	for _, dir := range extraWritable {
		dir = filepath.Clean(dir)
		args = append(args, "--bind", dir, dir)
	}
	if workspaceBound {
		args = append(args, "--chdir", workspace)
	}
	args = append(args, "--")
	return append(args, argv...)
}
