package claude

import "github.com/Y4NN777/7codagents-orch/internal/host/isolation"

// isolationBoundary resolves and verifies the configured launch boundary.
// Empty config means bubblewrap from PATH. The boundary is probed without
// launch credentials before every Start/Resume and Probe; any failure is
// fail-closed as host.ErrIsolationUnavailable.
func (h *Host) isolationBoundary() (string, error) {
	return isolation.Resolve(h.isolationPath, buildEnv(nil))
}

func isolationArgs(workspace string, argv ...string) []string {
	return isolation.Args(workspace, argv...)
}

func validIsolationPath(path string) error {
	return isolation.ValidPath(path)
}
