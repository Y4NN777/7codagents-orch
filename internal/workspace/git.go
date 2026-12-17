package workspace

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// MarkerName is written at the workspace root so Remove can refuse a directory
// it did not create.
const MarkerName = ".orch-workspace"

const markerHeader = "orch workspace v1\n"

// Git errors. Callers match them with errors.Is.
var (
	ErrGitUnavailable = errors.New("git is not available")
	ErrGitBaseline    = errors.New("cannot create the workspace baseline")
	ErrNotWorkspace   = errors.New("directory is not an orch workspace")
)

// Workspace is a disposable copy with its own Git baseline.
type Workspace struct {
	Root     string
	Revision string
}

// Materialize copies src into dest and commits the copy as the baseline
// revision. dest must not exist. On error dest is removed.
func Materialize(src, dest string) (Workspace, error) {
	if _, err := exec.LookPath("git"); err != nil {
		return Workspace{}, fmt.Errorf("%w: %v", ErrGitUnavailable, err)
	}
	srcAbs, destAbs, err := ValidatePaths(src, dest)
	if err != nil {
		return Workspace{}, err
	}
	if err := CopyTree(srcAbs, destAbs); err != nil {
		return Workspace{}, err
	}
	cleanup := func(cause error) (Workspace, error) {
		os.RemoveAll(destAbs)
		return Workspace{}, cause
	}
	marker := fmt.Sprintf("%ssource: %s\n", markerHeader, srcAbs)
	if err := os.WriteFile(filepath.Join(destAbs, MarkerName), []byte(marker), 0o644); err != nil {
		return cleanup(fmt.Errorf("%w: %v", ErrGitBaseline, err))
	}
	if err := git(destAbs, "init", "-q", "-b", "main"); err != nil {
		return cleanup(err)
	}
	if err := git(destAbs, "add", "-A", "-f"); err != nil {
		return cleanup(err)
	}
	if err := git(destAbs, "-c", "user.name=orch workspace",
		"-c", "user.email=orch@localhost", "commit", "-q", "-m", "orch: baseline"); err != nil {
		return cleanup(err)
	}
	revision, err := gitOutput(destAbs, "rev-parse", "HEAD")
	if err != nil {
		return cleanup(err)
	}
	status, err := gitOutput(destAbs, "status", "--porcelain")
	if err != nil {
		return cleanup(err)
	}
	if strings.TrimSpace(status) != "" {
		return cleanup(fmt.Errorf("%w: baseline is dirty", ErrGitBaseline))
	}
	return Workspace{Root: destAbs, Revision: strings.TrimSpace(revision)}, nil
}

func git(dir string, args ...string) error {
	_, err := gitOutput(dir, args...)
	return err
}

func gitOutput(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = gitEnv()
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%w: git %s: %v: %s", ErrGitBaseline, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

// gitEnv builds a clean environment for baseline commands. Inherited GIT_*
// variables could redirect the repository, index or configuration to an
// unrelated checkout, so none are passed through.
func gitEnv() []string {
	path := os.Getenv("PATH")
	if path == "" {
		path = "/usr/local/bin:/usr/bin:/bin"
	}
	tmp := os.Getenv("TMPDIR")
	if tmp == "" {
		tmp = os.TempDir()
	}
	return []string{
		"PATH=" + path,
		"HOME=/nonexistent",
		"XDG_CONFIG_HOME=/nonexistent",
		"TMPDIR=" + tmp,
		"LANG=C",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_AUTHOR_DATE=2000-01-01T00:00:00Z",
		"GIT_COMMITTER_DATE=2000-01-01T00:00:00Z",
	}
}
