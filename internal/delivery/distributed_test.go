package delivery

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestDistributedPeers(t *testing.T) {
	if os.Getenv("ORCH_DISTRIBUTED_BINARY") == "" {
		t.Skip("requires local Docker and static orch binary")
	}
	script, err := filepath.Abs("../../tests/distributed-smoke.sh")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", script)
	cmd.Dir = t.TempDir()
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	t.Log(string(output))
}
