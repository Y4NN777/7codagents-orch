package execution

import (
	"context"
	"errors"
	"io/fs"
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

func TestCheckLivenessTriState(t *testing.T) {
	identity, err := ProcessIdentity(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if got := CheckLiveness(os.Getpid(), identity); got != LivenessAlive {
		t.Fatalf("current process = %q, want alive", got)
	}
	if got := CheckLiveness(os.Getpid(), identity+"0"); got != LivenessDead {
		t.Fatalf("mismatched identity = %q, want dead", got)
	}
	if got := CheckLiveness(0x7fffffff, identity); got != LivenessDead {
		t.Fatalf("missing pid = %q, want dead", got)
	}
	if got := CheckLiveness(0, identity); got != LivenessUnknown {
		t.Fatalf("pid 0 = %q, want unknown", got)
	}
	if got := CheckLiveness(os.Getpid(), ""); got != LivenessUnknown {
		t.Fatalf("empty identity = %q, want unknown", got)
	}
}

func TestCheckLivenessClassifiesProcErrors(t *testing.T) {
	boot := func() (string, error) { return "boot", nil }
	aliveStat := func(int) (string, string, error) { return "S", "123", nil }
	cases := []struct {
		name string
		stat func(int) (string, string, error)
		boot func() (string, error)
		want Liveness
	}{
		{"missing", func(int) (string, string, error) { return "", "", fs.ErrNotExist }, boot, LivenessDead},
		{"esrch", func(int) (string, string, error) { return "", "", syscall.ESRCH }, boot, LivenessDead},
		{"zombie", func(int) (string, string, error) { return "Z", "123", nil }, func() (string, error) { return "", errors.New("unavailable") }, LivenessDead},
		{"permission", func(int) (string, string, error) { return "", "", fs.ErrPermission }, boot, LivenessUnknown},
		{"io", func(int) (string, string, error) { return "", "", errors.New("EIO") }, boot, LivenessUnknown},
		{"parse", func(int) (string, string, error) { return "", "", ErrProcessIdentity }, boot, LivenessUnknown},
		{"boot unavailable", aliveStat, func() (string, error) { return "", ErrProcessIdentity }, LivenessUnknown},
		{"mismatch", aliveStat, func() (string, error) { return "other", nil }, LivenessDead},
		{"match", aliveStat, boot, LivenessAlive},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := checkLiveness(4242, "boot:123", tc.stat, tc.boot); got != tc.want {
				t.Fatalf("liveness = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestReadProcStatMissingWrapsNotExist(t *testing.T) {
	_, _, err := readProcStat(0x7fffffff)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("error = %v, want fs.ErrNotExist", err)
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
