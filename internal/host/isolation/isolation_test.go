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
