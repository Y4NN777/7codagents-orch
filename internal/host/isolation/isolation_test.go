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

func TestArgsWrapWorkspaceAndCommand(t *testing.T) {
	got := Args("/tmp/ws/../ws/", "/usr/bin/true", "--flag")
	want := []string{
		"--die-with-parent", "--unshare-pid", "--unshare-ipc", "--unshare-uts",
		"--ro-bind", "/", "/", "--bind", "/tmp/ws", "/tmp/ws", "--chdir", "/tmp/ws",
		"--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp", "--", "/usr/bin/true", "--flag",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Args = %q, want %q", got, want)
	}
	if joined := strings.Join(Args("", "/usr/bin/true"), " "); strings.Contains(joined, "--bind") {
		t.Fatalf("empty workspace should not bind: %q", joined)
	}
}
