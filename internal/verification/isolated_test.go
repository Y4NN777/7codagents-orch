package verification

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/workspace"
)

func isolatedFixture(t *testing.T, script string) (string, mission.Goal, workspace.Artifact) {
	t.Helper()
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "test.sh"), []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	ws, err := workspace.Materialize(src, filepath.Join(t.TempDir(), "ws"))
	if err != nil {
		t.Fatal(err)
	}
	base, err := workspace.Fingerprint(ws.Root)
	if err != nil {
		t.Fatal(err)
	}
	return ws.Root, mission.Goal{Criteria: []mission.Criterion{{ID: "A", Mandatory: true, Statement: "boundaries"}}, Constraints: []string{fmt.Sprintf("check:A:%x:test.sh", sha256.Sum256([]byte(script)))}}, base
}

func TestNoLocalFallback(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "unexpected")
	root, goal, base := isolatedFixture(t, fmt.Sprintf("touch %q\n", marker))
	profile := Native(base)
	profile.launcher = filepath.Join(t.TempDir(), "absent")
	report, err := profile.Run(context.Background(), root, goal)
	if err != nil || report.Decision != "BLOCKED" || report.Criteria[0].Status != "unknown" {
		t.Fatal(report, err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("ran check outside boundary")
	}
	args := strings.Join(profile.command("/input", "test.sh"), " ")
	for _, want := range []string{"--unshare-all", "--clearenv", "--ro-bind /input /artifact", "--chdir /artifact", "-- /bin/bash -- test.sh"} {
		if !strings.Contains(args, want) {
			t.Fatalf("missing %q in %q", want, args)
		}
	}
	if strings.Contains(args, "--ro-bind / /") {
		t.Fatal("host root exposed")
	}
}

func TestNativeRealIsolation(t *testing.T) {
	if os.Getenv("ORCH_VERIFY_ISOLATION") != "1" {
		t.Skip("opt-in Linux isolation test")
	}
	ns, err := os.Readlink("/proc/self/ns/net")
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(t.TempDir(), "private")
	if err := os.WriteFile(marker, []byte("hidden"), 0600); err != nil {
		t.Fatal(err)
	}
	script := fmt.Sprintf(`set -eu
test "$PWD" = /artifact
test -z "${SECRET_TEST_VALUE:-}"
test ! -e %q
test ! -e /etc/passwd
test ! -e /home
test ! -e .git
test ! -e .orch
test "$(readlink /proc/self/ns/net)" != %q
if touch attempted-write 2>/dev/null; then exit 1; fi
touch /tmp/ok
`, marker, ns)
	t.Setenv("SECRET_TEST_VALUE", "test")
	root, goal, base := isolatedFixture(t, script)
	report, err := Native(base).Run(context.Background(), root, goal)
	if err != nil || report.Decision != "READY" {
		t.Fatal(report, err)
	}
}
