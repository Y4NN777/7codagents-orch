package execution

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestDockerContract(t *testing.T) {
	j := DockerJob{Operation: "../bad", Script: "true", Tool: "direct.sha256"}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if !errors.Is(j.Run(ctx, &bytes.Buffer{}), ErrInvalidSpec) {
		t.Fatal("accepted invalid identity")
	}
	j.Operation = "A"
	if !errors.Is(j.Run(context.Background(), &bytes.Buffer{}), ErrInvalidSpec) {
		t.Fatal("accepted missing deadline")
	}
	if !errors.Is(RemoveStopped(ctx, "short", "A"), ErrInvalidSpec) {
		t.Fatal("accepted short identity")
	}
}

func TestDockerLifecycle(t *testing.T) {
	if os.Getenv("ORCH_VERIFY_DOCKER") != "1" {
		t.Skip("requires pinned local image")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	j := DockerJob{Tool: "direct.sha256", Operation: "Test.1", Input: "a\x00b\n", Script: `set -eu
test "$1" = direct.sha256 && test "$2" = Test.1 || exit 1
test "$(id -u)" = 65534
test "$(ls /sys/class/net)" = lo
test ! -S /var/run/docker.sock
test "${ORCH_PROBE-unset}" = unset
grep -Eq '^NoNewPrivs:[[:space:]]+1$' /proc/self/status
grep -Eq '^CapEff:[[:space:]]+0+$' /proc/self/status
test "$(cat /sys/fs/cgroup/pids.max)" = 32
test "$(cat /sys/fs/cgroup/memory.max)" = 134217728
if touch /tmp/not-allowed 2>/dev/null; then exit 1; fi
cat input`}
	t.Setenv("ORCH_PROBE", "private")
	t.Setenv("DOCKER_HOST", "unix:///missing")
	var out bytes.Buffer
	if err := j.Run(ctx, &out); err != nil || out.String() != j.Input {
		t.Fatal(err, out.String())
	}
	j.Script = "exit 7"
	if err := j.Run(ctx, &out); err == nil {
		t.Fatal("accepted nonzero exit")
	}
	j.Script = "sleep 30"
	cid, err := j.create(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer dockerCmd(context.Background(), "rm", "-f", cid).Run()
	if err = RemoveStopped(ctx, cid, "other"); err == nil {
		t.Fatal("removed foreign container")
	}
	if err = dockerCmd(ctx, "start", cid).Run(); err != nil {
		t.Fatal(err)
	}
	if err = RemoveStopped(ctx, cid, j.Operation); err == nil {
		t.Fatal("removed live container")
	}
	if err = dockerCmd(ctx, "kill", cid).Run(); err != nil {
		t.Fatal(err)
	}
	if err = RemoveStopped(ctx, cid, j.Operation); err != nil {
		t.Fatal(err)
	}
	done, stop := context.WithCancel(ctx)
	defer stop()
	j.Script = "printf ready; sleep 30"
	start := time.Now()
	if err = j.Run(done, signalOutput{stop}); !errors.Is(err, context.Canceled) || time.Since(start) > 10*time.Second {
		t.Fatal("cancellation", err)
	}
	ids, err := dockerCmd(ctx, "ps", "-aq", "--filter", "label="+operationLabel+"="+j.Operation).Output()
	if err != nil || strings.TrimSpace(string(ids)) != "" {
		t.Fatal("leak", err, string(ids))
	}
}

type signalOutput struct{ stop context.CancelFunc }

func (s signalOutput) Write(p []byte) (int, error) { s.stop(); return len(p), nil }

func TestDockerDetachedDeadline(t *testing.T) {
	if os.Getenv("ORCH_VERIFY_DOCKER") != "1" {
		t.Skip("requires pinned local image")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	short, stop := context.WithTimeout(ctx, 3*time.Second)
	defer stop()
	j := DockerJob{Operation: "Detached", Tool: "direct.sha256", Script: "sleep 30"}
	cid, err := j.create(short)
	if err != nil {
		t.Fatal(err)
	}
	defer dockerCmd(context.Background(), "rm", "-f", cid).Run()
	// Leave the input stream open without an attaching client.
	if err = dockerCmd(ctx, "start", cid).Run(); err != nil {
		t.Fatal(err)
	}
	status, err := dockerCmd(ctx, "wait", cid).Output()
	if err != nil || string(status) != "137\n" {
		t.Fatal(err, string(status))
	}
	if err = RemoveStopped(ctx, cid, j.Operation); err != nil {
		t.Fatal(err)
	}
}
