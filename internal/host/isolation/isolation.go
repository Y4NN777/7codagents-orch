// Package isolation verifies and wraps native commands in a bubblewrap-style
// execution boundary. Verification runs the configured launcher against a
// harmless true executable before every use; failures are fail-closed.
package isolation

import (
	"bytes"
	"context"
	"errors"
	"fmt"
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

// Args wraps a native command in the bubblewrap-style boundary. The workspace
// is the only writable host directory; it is bind-mounted at the same absolute
// path and the command starts there. Everything else is mounted read-only and
// a fresh /proc, /dev and /tmp are provided.
func Args(workspace string, argv ...string) []string {
	// Order matters: the fresh /tmp must be mounted before binding the
	// workspace, otherwise a workspace under /tmp would be hidden by the
	// later tmpfs mount.
	args := []string{"--die-with-parent", "--unshare-pid", "--unshare-ipc", "--unshare-uts", "--ro-bind", "/", "/",
		"--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp"}
	if workspace != "" {
		workspace = filepath.Clean(workspace)
		args = append(args, "--bind", workspace, workspace, "--chdir", workspace)
	}
	args = append(args, "--")
	return append(args, argv...)
}
