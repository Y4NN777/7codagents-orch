package execution

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestProcessIdentityIsStable(t *testing.T) {
	first, err := ProcessIdentity(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	second, err := ProcessIdentity(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("identity changed: %q vs %q", first, second)
	}
	bootID, err := readBootID()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(first, bootID+":") {
		t.Fatalf("identity %q does not start with boot id %q", first, bootID)
	}
	if _, err := ProcessIdentity(0); err == nil {
		t.Fatal("pid 0 must not have an identity")
	}
}

func TestAliveDetectsCurrentProcess(t *testing.T) {
	identity, err := ProcessIdentity(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if !Alive(os.Getpid(), identity) {
		t.Fatal("current process should be alive")
	}
	if Alive(os.Getpid(), identity+"0") {
		t.Fatal("mismatched identity must not be alive")
	}
	if Alive(os.Getpid(), "") {
		t.Fatal("empty identity must not be alive")
	}
	if Alive(0, identity) {
		t.Fatal("pid 0 must not be alive")
	}
}

func TestAliveFalseAfterExit(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh not installed")
	}
	cmd := exec.Command(sh, "-c", "sleep 0.2")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	identity, err := ProcessIdentity(pid)
	if err != nil {
		cmd.Wait()
		t.Fatal(err)
	}
	if !Alive(pid, identity) {
		cmd.Wait()
		t.Fatal("started process should be alive")
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	if Alive(pid, identity) {
		t.Fatalf("reaped process %d reported alive", pid)
	}
}

func TestAliveFalseForZombie(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh not installed")
	}
	cmd := exec.Command(sh, "-c", "exit 0")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	defer cmd.Wait()
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	identity, err := ProcessIdentity(pid)
	if err != nil {
		t.Fatalf("identity of zombie: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		state, _, err := readProcStat(pid)
		if err != nil {
			t.Fatalf("stat of unreaped child: %v", err)
		}
		if state == "Z" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("child never became a zombie, state = %q", state)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if Alive(pid, identity) {
		t.Fatalf("zombie %d reported alive", pid)
	}
}

func TestRunRecordsIdentity(t *testing.T) {
	spec := shSpec(t, `sleep 0.2`)
	var (
		hookPID      int
		hookIdentity string
	)
	spec.OnStart = func(ctx context.Context, pid int, identity string) error {
		hookPID, hookIdentity = pid, identity
		return nil
	}
	res, err := Run(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if hookPID != res.PID {
		t.Fatalf("hook pid = %d, result pid = %d", hookPID, res.PID)
	}
	if hookIdentity == "" || hookIdentity != res.PIDStart {
		t.Fatalf("hook identity = %q, result identity = %q", hookIdentity, res.PIDStart)
	}
	if Alive(res.PID, res.PIDStart) {
		t.Fatalf("reaped process %d reported alive", res.PID)
	}
}
