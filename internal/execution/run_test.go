package execution

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func shSpec(t *testing.T, script string) Spec {
	t.Helper()
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh not installed")
	}
	dir := t.TempDir()
	return Spec{
		Argv:       []string{sh, "-c", script},
		Dir:        dir,
		StdoutPath: filepath.Join(dir, "stdout.log"),
		StderrPath: filepath.Join(dir, "stderr.log"),
	}
}

func TestRunCapturesStreams(t *testing.T) {
	spec := shSpec(t, `printf 'hello'; printf 'oops' >&2`)
	before := time.Now().Add(-time.Second)
	res, err := Run(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != Exited {
		t.Fatalf("outcome = %s", res.Outcome)
	}
	if res.ExitCode != 0 || res.Signal != 0 {
		t.Fatalf("exit = %d signal = %d", res.ExitCode, res.Signal)
	}
	if res.PID <= 0 {
		t.Fatalf("pid = %d", res.PID)
	}
	if res.StartedAt.Before(before) || res.EndedAt.Before(res.StartedAt) {
		t.Fatalf("timestamps: start=%v end=%v", res.StartedAt, res.EndedAt)
	}
	if res.Duration < 0 {
		t.Fatalf("duration = %v", res.Duration)
	}
	stdout, err := os.ReadFile(spec.StdoutPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(stdout) != "hello" {
		t.Fatalf("stdout = %q", stdout)
	}
	stderr, err := os.ReadFile(spec.StderrPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(stderr) != "oops" {
		t.Fatalf("stderr = %q", stderr)
	}
}

func TestRunReportsFailure(t *testing.T) {
	spec := shSpec(t, `exit 3`)
	res, err := Run(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != Failed {
		t.Fatalf("outcome = %s", res.Outcome)
	}
	if res.ExitCode != 3 {
		t.Fatalf("exit code = %d", res.ExitCode)
	}
}

func TestRunReportsSignal(t *testing.T) {
	spec := shSpec(t, `kill -TERM $$`)
	res, err := Run(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != Signaled {
		t.Fatalf("outcome = %s", res.Outcome)
	}
	if res.Signal != 15 {
		t.Fatalf("signal = %d", res.Signal)
	}
	if res.ExitCode != -1 {
		t.Fatalf("exit code = %d", res.ExitCode)
	}
}

func TestRunUsesMinimalEnvironment(t *testing.T) {
	t.Setenv("SECRET_TOKEN", "do-not-pass")
	spec := shSpec(t, `printf '%s' "$SECRET_TOKEN"`)
	res, err := Run(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != Exited {
		t.Fatalf("outcome = %s", res.Outcome)
	}
	stdout, err := os.ReadFile(spec.StdoutPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(stdout) != "" {
		t.Fatalf("worker saw SECRET_TOKEN = %q", stdout)
	}
}

func TestRunRejectsInvalidSpec(t *testing.T) {
	spec := shSpec(t, `true`)
	spec.Argv = nil
	if _, err := Run(context.Background(), spec); !errors.Is(err, ErrInvalidSpec) {
		t.Fatalf("error = %v", err)
	}
	if _, err := os.Stat(spec.StdoutPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stdout created for an invalid spec: %v", err)
	}
}
