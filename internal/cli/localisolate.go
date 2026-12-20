package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/Y4NN777/7codagents-orch/internal/host/isolation"
)

// isolationProbeEnv returns the minimal environment used to verify an
// isolation boundary without credentials or unrelated variables.
func isolationProbeEnv() []string {
	env := make([]string, 0, 5)
	for _, key := range []string{"PATH", "HOME", "TMPDIR", "LANG", "TZ"} {
		if value, ok := os.LookupEnv(key); ok && value != "" {
			env = append(env, key+"="+value)
		}
	}
	return env
}

// resolveLocalBoundary verifies the configured isolation launcher before a
// local attempt is recorded. Empty ORCH_ISOLATION means "bwrap" from PATH;
// any missing or failing boundary is refused with ExitUnsupported.
func resolveLocalBoundary() (string, error) {
	path, err := isolation.Resolve(strings.TrimSpace(os.Getenv("ORCH_ISOLATION")), isolationProbeEnv())
	if err != nil {
		return "", &codedError{code: ExitUnsupported, kind: "unsupported",
			err: fmt.Errorf("mission run: local isolation unavailable: %w", err)}
	}
	return path, nil
}

// wrapLocalArgv prepends the verified boundary around the worker argv. The
// workspace is bind-mounted read-only root plus writable workspace by
// isolation.Args; the boundary does not isolate the network.
func wrapLocalArgv(boundary, workspace string, argv []string) []string {
	wrapped := []string{boundary}
	return append(wrapped, isolation.Args(workspace, argv...)...)
}
