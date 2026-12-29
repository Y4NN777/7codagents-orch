package verification

import (
	"github.com/Y4NN777/7codagents-orch/internal/execution"
	"github.com/Y4NN777/7codagents-orch/internal/workspace"
)

// Profile binds inspection and execution together. The zero value is the
// original trusted fixture verifier. A native profile always needs a baseline
// and the system bubblewrap binary, even when either is unavailable.
type Profile struct {
	base     *workspace.Artifact
	launcher string
}

func Native(base workspace.Artifact) Profile {
	return Profile{base: &base, launcher: "/usr/bin/bwrap"}
}

func (p Profile) Identity() string {
	if p.base != nil {
		return "orch/isolated-bash-v1"
	}
	return "orch/local-bash-v1"
}

func (p Profile) Fingerprint(root string) (workspace.Artifact, error) {
	if p.base != nil {
		return workspace.NativeFingerprint(root, *p.base)
	}
	return workspace.Fingerprint(root)
}

// Start with an empty filesystem. Mount only the Debian merged-/usr runtime
// and the read-only snapshot. No inherited user configuration or network.
func (p Profile) command(dir, script string) []string {
	if p.base == nil {
		return []string{"/bin/bash", "--", script}
	}
	return execution.IsolatedBash(p.launcher, dir, script)
}
