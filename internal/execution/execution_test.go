package execution

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestSpecValidate(t *testing.T) {
	dir := t.TempDir()
	stdout := filepath.Join(dir, "out.log")
	stderr := filepath.Join(dir, "err.log")
	valid := Spec{Argv: []string{"true"}, Dir: dir, StdoutPath: stdout, StderrPath: stderr}
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}

	cases := map[string]Spec{
		"empty argv":        {Dir: dir, StdoutPath: stdout, StderrPath: stderr},
		"blank argv":        {Argv: []string{" "}, Dir: dir, StdoutPath: stdout, StderrPath: stderr},
		"empty dir":         {Argv: []string{"true"}, StdoutPath: stdout, StderrPath: stderr},
		"missing dir":       {Argv: []string{"true"}, Dir: filepath.Join(dir, "nope"), StdoutPath: stdout, StderrPath: stderr},
		"negative timeout":  {Argv: []string{"true"}, Dir: dir, Timeout: -1, StdoutPath: stdout, StderrPath: stderr},
		"missing stdout":    {Argv: []string{"true"}, Dir: dir, StderrPath: stderr},
		"missing stderr":    {Argv: []string{"true"}, Dir: dir, StdoutPath: stdout},
		"same log path":     {Argv: []string{"true"}, Dir: dir, StdoutPath: stdout, StderrPath: stdout},
		"same cleaned path": {Argv: []string{"true"}, Dir: dir, StdoutPath: stdout, StderrPath: filepath.Join(dir, ".", "out.log")},
		"negative grace":    {Argv: []string{"true"}, Dir: dir, GracePeriod: -1, StdoutPath: stdout, StderrPath: stderr},
	}
	for name, spec := range cases {
		t.Run(name, func(t *testing.T) {
			if err := spec.Validate(); !errors.Is(err, ErrInvalidSpec) {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestDefaultEnvIsMinimal(t *testing.T) {
	t.Setenv("PATH", "/usr/bin")
	t.Setenv("HOME", "/home/test")
	t.Setenv("TMPDIR", "/tmp")
	t.Setenv("SECRET_TOKEN", "do-not-pass")
	env := DefaultEnv()
	for _, want := range []string{"PATH=/usr/bin", "HOME=/home/test", "TMPDIR=/tmp", "LANG=C.UTF-8", "TZ=UTC"} {
		if !containsLine(env, want) {
			t.Fatalf("missing %q in %v", want, env)
		}
	}
	if containsLine(env, "SECRET_TOKEN=do-not-pass") {
		t.Fatal("DefaultEnv leaked an unrelated variable")
	}
}

func containsLine(env []string, want string) bool {
	for _, entry := range env {
		if entry == want {
			return true
		}
	}
	return false
}

func TestOutcomeValid(t *testing.T) {
	for _, o := range []Outcome{Exited, Failed, TimedOut, Cancelled, Signaled} {
		if !o.Valid() {
			t.Errorf("%s should be valid", o)
		}
	}
	if Outcome("unknown").Valid() {
		t.Fatal("unknown outcome should be invalid")
	}
}
