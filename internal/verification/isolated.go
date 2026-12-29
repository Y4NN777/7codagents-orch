package verification

import (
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
	return []string{p.launcher, "--unshare-all", "--die-with-parent", "--new-session", "--cap-drop", "ALL",
		"--ro-bind", "/usr/bin", "/usr/bin", "--ro-bind", "/usr/lib", "/usr/lib", "--ro-bind", "/usr/lib64", "/usr/lib64",
		"--symlink", "usr/bin", "/bin", "--symlink", "usr/lib", "/lib", "--symlink", "usr/lib64", "/lib64",
		"--proc", "/proc", "--dev", "/dev", "--size", "67108864", "--tmpfs", "/tmp",
		"--ro-bind", dir, "/artifact", "--chdir", "/artifact",
		"--clearenv", "--setenv", "PATH", "/usr/bin:/bin", "--setenv", "LANG", "C", "--setenv", "HOME", "/tmp", "--setenv", "TMPDIR", "/tmp",
		"--", "/bin/bash", "--", script}
}
