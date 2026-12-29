package isolation

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestStartRegistered(t *testing.T) {
	for _, deny := range []bool{true, false} {
		path := filepath.Join(t.TempDir(), "marker")
		cmd := exec.Command("/bin/sh", "-c", `printf '%s:%s:' "$$" "$2" > "$1"; cat >> "$1"`, "stub", path, "literal $(data)")
		cmd.Stdin = strings.NewReader("unchanged prompt")
		refused := errors.New("not recorded")
		registered := 0
		identity, err := StartRegistered(cmd, func(pid int) (string, error) { return fmt.Sprint(pid), nil }, func(pid int, id string) error {
			if _, e := os.Stat(path); !errors.Is(e, os.ErrNotExist) || pid <= 0 || id != fmt.Sprint(pid) {
				t.Fatal(pid, id, e)
			}
			registered = pid
			if deny {
				return refused
			}
			return nil
		})
		if deny {
			if !errors.Is(err, refused) || cmd.ProcessState == nil || registered == 0 {
				t.Fatal(err)
			}
			if _, e := os.Stat(path); !errors.Is(e, os.ErrNotExist) {
				t.Fatal("command ran without registration")
			}
			continue
		}
		if err != nil || identity != fmt.Sprint(registered) {
			t.Fatal(identity, err)
		}
		if err := cmd.Wait(); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil || string(data) != identity+":literal $(data):unchanged prompt" {
			t.Fatal(string(data), err)
		}
	}
}

// Keep stdout inherited by the waiting shell. CombinedOutput cannot
// complete until that child exits and closes the last copy of the pipe.
func TestGateOwnerLoss(t *testing.T) {
	if marker := os.Getenv("ORCH_GATE_TEST_MARKER"); marker != "" {
		cmd := exec.Command("/bin/sh", "-c", `echo launched > "$1"`, "stub", marker)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		_, err := StartRegistered(cmd, func(pid int) (string, error) { return fmt.Sprint(pid), nil }, func(int, string) error {
			return syscall.Kill(os.Getpid(), syscall.SIGKILL)
		})
		t.Fatal("registration unexpectedly returned", err)
	}
	marker := filepath.Join(t.TempDir(), "marker")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestGateOwnerLoss$")
	child.WaitDelay = 5 * time.Second
	child.Env = append(os.Environ(), "ORCH_GATE_TEST_MARKER="+marker)
	out, err := child.CombinedOutput()
	if err == nil || ctx.Err() != nil || child.ProcessState == nil || child.ProcessState.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL || len(out) > 0 {
		t.Fatalf("controller exit %v %s", err, out)
	}
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("launched after controller loss")
	}
}
