package execution

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
)

// DockerImage pins the qualified local Debian bookworm-slim image config.
// No environment, image, mounts or engine endpoint are chosen by the worker.
const DockerImage = "sha256:8fc23199a66929a35c183c2592c022cd5a99f07fd512fc0e1b9cee4b7329fe2c"
const operationLabel = "org.7codagents.orch.provider-v1"

var containerID = regexp.MustCompile("^[a-f0-9]{64}$")
var ErrContainerUnknown = errors.New("container state unconfirmed")
var ErrContainerFailed = errors.New("container execution failed")

type DockerJob struct {
	Operation, Tool, Script, Input string
}

func dockerCmd(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "/usr/bin/docker", append([]string{"--host=unix:///var/run/docker.sock"}, args...)...)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=/nonexistent", "DOCKER_CONFIG=/nonexistent"}
	cmd.WaitDelay = time.Second
	return cmd
}

func (j DockerJob) create(ctx context.Context) (string, error) {
	deadline, ok := ctx.Deadline()
	left := time.Until(deadline)
	if !ok || left <= 0 || left > 24*time.Hour || !mission.ValidID(j.Operation) || !mission.ValidID(j.Tool) || len(j.Script) == 0 || len(j.Script) > 65536 || len(j.Input) > 1<<20 {
		return "", ErrInvalidSpec
	}
	// PID 1 enforces a second deadline even if the attaching client dies.
	seconds := fmt.Sprint(int64((left + time.Second - 1) / time.Second))
	raw, err := dockerCmd(ctx, "create", "--pull=never", "--interactive", "--network=none", "--read-only",
		"--user=65534:65534", "--cap-drop=ALL", "--security-opt=no-new-privileges",
		"--tmpfs=/work:rw,nosuid,noexec,nodev,size=4m,mode=0700,uid=65534,gid=65534",
		"--memory=128m", "--memory-swap=128m", "--cpus=1", "--pids-limit=32", "--log-driver=none",
		"--workdir=/work", "--label="+operationLabel+"="+j.Operation,
		"--entrypoint=/usr/bin/timeout", DockerImage, "-s", "KILL", seconds, "/bin/bash", "-ec",
		`test "$(cat /sys/fs/cgroup/memory.max)" = 134217728
test "$(cat /sys/fs/cgroup/pids.max)" = 32
test "$(cut -d' ' -f1 /sys/fs/cgroup/cpu.max)" = 100000
test "$(ls /sys/class/net)" = lo
test "$(id -u)" = 65534
test ! -w /tmp
grep -Eq '^NoNewPrivs:[[:space:]]+1$' /proc/self/status
grep -Eq '^CapEff:[[:space:]]+0+$' /proc/self/status
tar --no-same-owner -xf -; exec /usr/bin/env -i PATH=/usr/bin:/bin HOME=/work TMPDIR=/work LANG=C /bin/bash -- provider.sh "$1" "$2"`,
		"orch", j.Tool, j.Operation).Output()
	id := strings.TrimSpace(string(raw))
	if err != nil || !containerID.MatchString(id) {
		return "", ErrContainerUnknown
	}
	return id, nil
}

// RemoveStopped is for reconciliation after controller loss. Never force a
// removal here. Docker rechecks liveness at removal even if inspect raced.
func RemoveStopped(ctx context.Context, id, operation string) error {
	if !containerID.MatchString(id) || !mission.ValidID(operation) {
		return ErrInvalidSpec
	}
	raw, err := dockerCmd(ctx, "container", "inspect", "--format", `{{.Id}} {{.Image}} {{index .Config.Labels "`+operationLabel+`"}} {{.State.Status}}`, id).Output()
	expected := id + " " + DockerImage + " " + operation + " "
	if err != nil || string(raw) != expected+"exited\n" && string(raw) != expected+"created\n" {
		return ErrContainerUnknown
	}
	if dockerCmd(ctx, "rm", id).Run() != nil {
		return ErrContainerUnknown
	}
	return nil
}

// Run stages two fixed files over stdin. The caller supplies a streaming
// verifier. Only this launch's full immutable container ID can be forced.
func (j DockerJob) Run(ctx context.Context, output io.Writer) (err error) {
	if output == nil {
		return ErrInvalidSpec
	}
	id, err := j.create(ctx)
	if err != nil {
		return err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if dockerCmd(cleanup, "rm", "-f", id).Run() != nil {
			err = ErrContainerUnknown
		}
	}()
	var data bytes.Buffer
	tw := tar.NewWriter(&data)
	for _, file := range []struct{ name, body string }{{"provider.sh", j.Script}, {"input", j.Input}} {
		if err = tw.WriteHeader(&tar.Header{Name: file.name, Mode: 0400, Size: int64(len(file.body))}); err != nil {
			return err
		}
		if _, err = io.WriteString(tw, file.body); err != nil {
			return err
		}
	}
	if err = tw.Close(); err != nil {
		return err
	}
	cmd := dockerCmd(ctx, "start", "-ai", id)
	cmd.Stdin = &data
	cmd.Stdout = output
	err = cmd.Run()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return ErrContainerFailed
	}
	state, e := dockerCmd(ctx, "container", "inspect", "--format", "{{.State.Status}} {{.State.ExitCode}} {{.State.OOMKilled}}", id).Output()
	if e != nil || string(state) != "exited 0 false\n" {
		return ErrContainerFailed
	}
	return nil
}
