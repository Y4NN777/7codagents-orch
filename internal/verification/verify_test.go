package verification

import (
	"context"
	"crypto/sha256"
	"fmt"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/workspace"
	"os"
	"path/filepath"
	"testing"
)

func TestVerifyPinnedScripts(t *testing.T) {
	src := t.TempDir()
	script := "test -z \"$SECRET_TEST_VALUE\" && test ! -e .orch && test ! -e .git\n"
	t.Setenv("SECRET_TEST_VALUE", "fake")
	if err := os.WriteFile(filepath.Join(src, "test.sh"), []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	ws, err := workspace.Materialize(src, filepath.Join(t.TempDir(), "ws"))
	if err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(script)))
	pin := "check:C:" + digest + ":test.sh"
	for _, tc := range []struct {
		pins []string
		want string
	}{
		{[]string{pin}, "READY"}, {nil, "BLOCKED"}, {[]string{pin, pin}, "BLOCKED"},
		{[]string{"check:C:" + digest + ":../test.sh"}, "BLOCKED"},
		{[]string{"check:C:" + digest + ":.orch/output"}, "BLOCKED"},
		{[]string{pin, "check:other:" + digest + ":test.sh"}, "BLOCKED"},
	} {
		goal := mission.Goal{Statement: "goal", Criteria: []mission.Criterion{{ID: "C", Statement: "check", Mandatory: true}}, Constraints: tc.pins}
		report, err := Run(context.Background(), ws.Root, goal)
		if err != nil || report.Decision != tc.want {
			t.Fatalf("%v => %v: %v", tc.pins, report, err)
		}
	}
}
