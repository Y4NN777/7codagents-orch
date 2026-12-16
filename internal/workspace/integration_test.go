package workspace

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestMaterializeFixture proves the workspace works on the repository's own
// deterministic fixture, including its executable bit and acceptance script.
func TestMaterializeFixture(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	src, err := filepath.Abs(filepath.Join("..", "..", "tests", "fixtures", "feature-repo"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(src); err != nil {
		t.Skipf("fixture missing: %v", err)
	}
	ws, err := Materialize(src, filepath.Join(t.TempDir(), "workspace"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws.Remove() })

	info, err := os.Stat(filepath.Join(ws.Root, "greet.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o100 == 0 {
		t.Fatalf("greet.sh lost its executable bit: %v", info.Mode())
	}

	cmd := exec.Command("bash", "tests/acceptance.sh")
	cmd.Dir = ws.Root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("copied fixture fails its acceptance: %v\n%s", err, out)
	}
}
