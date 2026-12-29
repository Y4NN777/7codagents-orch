package execution

// IsolatedBash exposes one read-only input directory and the merged-/usr
// Bash runtime in new namespaces. Never fall back to unsandboxed execution.
func IsolatedBash(launcher, dir, script string) []string {
	return []string{launcher, "--unshare-all", "--die-with-parent", "--new-session", "--cap-drop", "ALL",
		"--ro-bind", "/usr/bin", "/usr/bin", "--ro-bind", "/usr/lib", "/usr/lib", "--ro-bind", "/usr/lib64", "/usr/lib64",
		"--symlink", "usr/bin", "/bin", "--symlink", "usr/lib", "/lib", "--symlink", "usr/lib64", "/lib64",
		"--proc", "/proc", "--dev", "/dev", "--size", "67108864", "--tmpfs", "/tmp",
		"--ro-bind", dir, "/artifact", "--chdir", "/artifact",
		"--clearenv", "--setenv", "PATH", "/usr/bin:/bin", "--setenv", "LANG", "C", "--setenv", "HOME", "/tmp", "--setenv", "TMPDIR", "/tmp",
		"--", "/bin/bash", "--", script}
}
