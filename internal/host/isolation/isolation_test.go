package isolation

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Y4NN777/7codagents-orch/internal/host"
)

func TestValidPathRejectsControlCharacters(t *testing.T) {
	for _, path := range []string{"", "/usr/bin/bwrap", "custom-boundary"} {
		if err := ValidPath(path); err != nil {
			t.Errorf("ValidPath(%q) = %v", path, err)
		}
	}
	for _, path := range []string{"bad\x00path", "bad\npath", "bad\rpath"} {
		if err := ValidPath(path); err == nil {
			t.Errorf("ValidPath(%q) = nil, want error", path)
		}
	}
}

func TestResolveFailsClosed(t *testing.T) {
	if _, err := Resolve(filepath.Join(t.TempDir(), "missing-boundary"), nil); !errors.Is(err, host.ErrIsolationUnavailable) {
		t.Fatalf("missing boundary error = %v, want ErrIsolationUnavailable", err)
	}
	failing := filepath.Join(t.TempDir(), "failing-boundary")
	if err := os.WriteFile(failing, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Resolve(failing, []string{"PATH=/usr/bin:/bin"}); !errors.Is(err, host.ErrIsolationUnavailable) {
		t.Fatalf("failing boundary error = %v, want ErrIsolationUnavailable", err)
	}
}

func TestResolveIncludesBoundedProbeStderr(t *testing.T) {
	dir := t.TempDir()
	failing := filepath.Join(dir, "failing-boundary")
	script := "#!/bin/sh\nprintf 'bwrap: setting up uid map: Permission denied\\n' >&2\nexit 1\n"
	if err := os.WriteFile(failing, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := Resolve(failing, []string{"PATH=/usr/bin:/bin"})
	if !errors.Is(err, host.ErrIsolationUnavailable) ||
		!strings.Contains(err.Error(), "boundary probe failed: exit status 1: bwrap: setting up uid map: Permission denied") {
		t.Fatalf("failing boundary error = %v", err)
	}

	noisy := filepath.Join(dir, "noisy-boundary")
	script = "#!/bin/sh\ni=0\nwhile [ $i -lt 600 ]; do printf 'q' >&2; i=$((i+1)); done\nprintf 'END' >&2\nexit 1\n"
	if err := os.WriteFile(noisy, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err = Resolve(noisy, []string{"PATH=/usr/bin:/bin"})
	if !errors.Is(err, host.ErrIsolationUnavailable) {
		t.Fatalf("noisy boundary error = %v", err)
	}
	if strings.Contains(err.Error(), "END") || strings.Count(err.Error(), "q") != maxProbeDetail {
		t.Fatalf("noisy boundary detail not bounded to %d bytes: %v", maxProbeDetail, err)
	}
}

func TestArgsWrapWorkspaceAndCommand(t *testing.T) {
	got := Args("/tmp/ws/../ws/", "/usr/bin/true", "--flag")
	want := []string{
		"--die-with-parent", "--unshare-pid", "--unshare-ipc", "--unshare-uts",
		"--ro-bind", "/", "/", "--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp",
		"--bind", "/tmp/ws", "/tmp/ws", "--chdir", "/tmp/ws", "--", "/usr/bin/true", "--flag",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Args = %q, want %q", got, want)
	}
	if joined := strings.Join(Args("", "/usr/bin/true"), " "); strings.Contains(joined, "--bind") {
		t.Fatalf("empty workspace should not bind: %q", joined)
	}
}

func TestValidateWritableRejectsSymlinkAliases(t *testing.T) {
	base := t.TempDir()
	workspace := filepath.Join(base, "ws")
	nested := filepath.Join(workspace, "nested")
	sibling := filepath.Join(base, "state")
	for _, dir := range []string{nested, sibling} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	symlink := func(name, target string) string {
		t.Helper()
		link := filepath.Join(base, name)
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		return link
	}
	aliasWorkspace := symlink("alias-ws", workspace)
	aliasNested := symlink("alias-nested", nested)
	aliasState := symlink("alias-state", sibling)
	aliasRoot := symlink("alias-root", string(filepath.Separator))
	cases := map[string][]string{
		"symlink to workspace":       {aliasWorkspace},
		"symlink into workspace":     {aliasNested},
		"path through alias to ws":   {filepath.Join(aliasWorkspace, "child")},
		"symlink to filesystem root": {aliasRoot},
	}
	if err := os.Mkdir(filepath.Join(workspace, "child"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, paths := range cases {
		t.Run(name, func(t *testing.T) {
			if err := ValidateWritable(workspace, paths); err == nil {
				t.Fatalf("ValidateWritable(%q) = nil, want error", paths)
			}
		})
	}
	if err := ValidateWritable(workspace, []string{aliasState}); err != nil {
		t.Fatalf("symlink to sibling state rejected: %v", err)
	}
	if err := ValidateWritable(aliasWorkspace, []string{workspace}); err == nil {
		t.Fatal("workspace symlink alias accepted as a separate writable directory")
	}
}

func TestArgsWithWritableBindsStateBeforeChdir(t *testing.T) {
	got := ArgsWithWritable("/tmp/ws", []string{"/var/tmp/state/"}, "/usr/bin/true", "--flag")
	want := []string{
		"--die-with-parent", "--unshare-pid", "--unshare-ipc", "--unshare-uts",
		"--ro-bind", "/", "/", "--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp",
		"--bind", "/tmp/ws", "/tmp/ws", "--bind", "/var/tmp/state", "/var/tmp/state",
		"--chdir", "/tmp/ws", "--", "/usr/bin/true", "--flag",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ArgsWithWritable = %q, want %q", got, want)
	}
}

func TestValidateWritable(t *testing.T) {
	base := t.TempDir()
	workspace := filepath.Join(base, "ws")
	inside := filepath.Join(workspace, "nested")
	sibling := filepath.Join(base, "state")
	if err := os.MkdirAll(inside, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(sibling, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(base, "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ValidateWritable(workspace, []string{sibling}); err != nil {
		t.Fatalf("sibling state rejected: %v", err)
	}
	relative := filepath.Join(base, "relative")
	cases := map[string][]string{
		"workspace itself":  {workspace},
		"inside workspace":  {inside},
		"workspace parent":  {base},
		"filesystem root":   {"/"},
		"relative":          {relative},
		"missing":           {filepath.Join(base, "missing")},
		"not a directory":   {file},
		"control character": {sibling + "\n"},
	}
	for name, paths := range cases {
		t.Run(name, func(t *testing.T) {
			if err := ValidateWritable(workspace, paths); err == nil {
				t.Fatalf("ValidateWritable(%q) = nil, want error", paths)
			}
		})
	}
}
