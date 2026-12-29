package coordination

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/execution"
	"golang.org/x/sys/unix"
)

// boundedOutput cancels the invocation on overflow even if the script
// ignores SIGPIPE. Stderr goes to the null device.
type boundedOutput struct {
	data     bytes.Buffer
	cancel   context.CancelFunc
	overflow bool
}

func (w *boundedOutput) Write(b []byte) (int, error) {
	if len(b) > maxOutput-w.data.Len() {
		w.overflow = true
		w.cancel()
		return 0, errors.New("assignment output too large")
	}
	return w.data.Write(b)
}
func localWorker(parent context.Context, a assignment, inputs map[string][]byte) ([]byte, error) {
	root, err := os.MkdirTemp("", "orch-assignment-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(root)
	const script = ".assignment.sh"
	if err := os.WriteFile(filepath.Join(root, script), a.script, 0600); err != nil {
		return nil, err
	}
	for path, data := range inputs {
		if err := os.WriteFile(filepath.Join(root, path), data, 0600); err != nil {
			return nil, err
		}
	}
	argv := execution.IsolatedBash("/usr/bin/bwrap", root, script)
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	output := &boundedOutput{cancel: cancel}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = root
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LANG=C"}
	cmd.Stdout = output
	cmd.WaitDelay = time.Second
	err = cmd.Run()
	if parent.Err() != nil {
		return nil, parent.Err()
	}
	if output.overflow {
		return nil, errors.New("assignment output too large")
	}
	if err != nil {
		return nil, fmt.Errorf("isolated execution: %w", err)
	}
	return output.data.Bytes(), nil
}

// Execute publishes a single new directory only after every output passed.
// Native workspaces keep their own independent verification/approval gate.
func (p Plan) Execute(ctx context.Context, root string, emit Journal) error {
	if _, ok := ctx.Deadline(); !ok {
		return errors.New("assignment deadline required")
	}
	dest := filepath.Join(root, "results")
	if _, err := os.Lstat(dest); !os.IsNotExist(err) {
		return fmt.Errorf("%w: results unavailable", ErrPlan)
	}
	stage, err := os.MkdirTemp(root, ".integration-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	outputs, err := p.run(ctx, localWorker, emit)
	if err != nil {
		return err
	}
	for name, data := range outputs {
		if err := os.WriteFile(filepath.Join(stage, name), data, 0600); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return unix.Renameat2(unix.AT_FDCWD, stage, unix.AT_FDCWD, dest, unix.RENAME_NOREPLACE)
}
