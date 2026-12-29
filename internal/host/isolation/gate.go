package isolation

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
)

// StartRegistered holds the launcher behind an anonymous pipe until the
// controller durably records its process identity. exec preserves the PID
// and start time. Losing the only writer before release makes read fail.
// The command and arguments are passed as positional parameters, never as
// shell source. FD 3 is closed before executing the isolation boundary.
func StartRegistered(cmd *exec.Cmd, identity func(int) (string, error), record func(int, string) error) (string, error) {
	if record == nil || identity == nil || !filepath.IsAbs(cmd.Path) || len(cmd.ExtraFiles) != 0 || len(cmd.Args) == 0 {
		return "", errors.New("invalid launch gate")
	}
	read, write, err := os.Pipe()
	if err != nil {
		return "", err
	}
	defer read.Close()
	defer write.Close()
	const gate = `IFS= read -r permission <&3 && [ "$permission" = go ] || exit 125
exec 3<&-
exec "$@"`
	cmd.Args = append([]string{"/bin/sh", "-c", gate, "orch-gate", cmd.Path}, cmd.Args[1:]...)
	cmd.Path = "/bin/sh"
	cmd.ExtraFiles = []*os.File{read}
	if err := cmd.Start(); err != nil {
		return "", err
	}
	read.Close()
	pid := cmd.Process.Pid
	id, err := identity(pid)
	if err == nil && id == "" {
		err = errors.New("missing process identity")
	}
	if err == nil {
		err = record(pid, id)
	}
	if err == nil {
		_, err = write.WriteString("go\n")
	}
	if err != nil {
		write.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return "", err
	}
	return id, nil
}
