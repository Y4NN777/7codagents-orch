package claude

import (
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
	defaultIsolationBinary = "bwrap"
	isolationProbeTimeout  = 2 * time.Second
	isolationProbeWait     = 500 * time.Millisecond
)

// isolationBoundary resolves and verifies the configured launch boundary.
// Empty config means bubblewrap from PATH. The boundary is probed without
// launch credentials before every Start and Probe; any failure is fail-closed
// as host.ErrIsolationUnavailable.
func (h *Host) isolationBoundary() (string, error) {
	configured := strings.TrimSpace(h.isolationPath)
	if configured == "" {
		configured = defaultIsolationBinary
	}
	path, err := exec.LookPath(configured)
	if err != nil {
		return "", fmt.Errorf("%w: boundary %q: %v", host.ErrIsolationUnavailable, configured, err)
	}
	if err := probeIsolation(path); err != nil {
		return "", fmt.Errorf("%w: %v", host.ErrIsolationUnavailable, err)
	}
	return path, nil
}

func probeIsolation(boundary string) error {
	truePath, err := exec.LookPath("true")
	if err != nil {
		return fmt.Errorf("boundary probe: true executable: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), isolationProbeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, boundary, isolationArgs("", truePath)...)
	cmd.Env = buildEnv(nil)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = isolationProbeWait
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		return cmd.Process.Kill()
	}
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("boundary probe timed out after %s", isolationProbeTimeout)
		}
		return fmt.Errorf("boundary probe failed: %v", err)
	}
	return nil
}

// isolationArgs wraps a native command in the bubblewrap-style boundary. The
// workspace is the only writable host directory; it is bind-mounted at the
// same absolute path and the command starts there. Everything else is mounted
// read-only and a fresh /dev, /proc and /tmp are provided.
func isolationArgs(workspace string, argv ...string) []string {
	args := []string{"--die-with-parent", "--unshare-pid", "--unshare-ipc", "--unshare-uts", "--ro-bind", "/", "/"}
	if workspace != "" {
		workspace = filepath.Clean(workspace)
		args = append(args, "--bind", workspace, workspace, "--chdir", workspace)
	}
	args = append(args, "--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp", "--")
	return append(args, argv...)
}

// validIsolationPath is used only to reject obviously malformed configuration
// before resolving it. Existence and executability are checked at probe time.
func validIsolationPath(path string) error {
	if path == "" {
		return nil
	}
	if strings.ContainsAny(path, "\x00\r\n") {
		return errors.New("invalid isolation boundary path")
	}
	return nil
}
