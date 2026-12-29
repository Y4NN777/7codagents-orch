package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/Y4NN777/7codagents-orch/internal/execution"
	"github.com/Y4NN777/7codagents-orch/internal/provider"
)

func TestWorkflowDocker(t *testing.T) {
	root := t.TempDir()
	db := dbPath(t)
	path := "../../providers/reference.sh"
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	local, _ := provider.New(data)
	docker, _ := provider.NewDocker(data)
	profile := filepath.Join(root, "policy")
	spec := filepath.Join(root, "spec")
	write := func(fp string) {
		raw := fmt.Sprintf(`{"version":1,"workspace_root":%q,"timeout_seconds":20,"max_attempts":1,"rules":[{"actor":"controller","action":"delegate","resource":"delegate.uppercase@%s","effect":"allow"},{"actor":"controller","action":"invoke","resource":"direct.sha256@%s","effect":"allow"}]}`, root, fp, fp)
		if err := os.WriteFile(profile, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(local.Fingerprint())
	if err := os.WriteFile(spec, []byte(`{"version":1,"id":"W","input":"abc","steps":[{"tool":"delegate.uppercase"},{"tool":"direct.sha256"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"workflow", "capabilities", "--profile", profile, "--provider", path, "--provider-backend", "docker"}
	code, env := runDB(t, db, args...)
	if code != 0 {
		t.Fatal(code, env.Error)
	}
	caps := resultMap(t, env)
	if caps["provider_backend"] != "docker" || caps["provider_image"] != execution.DockerImage || caps["provider_digest"] != docker.Fingerprint() || caps["executed"] != false || caps["tools"].(map[string]any)[provider.Upper] != "denied" {
		t.Fatal(caps)
	}
	for _, bad := range [][]string{append(args[:4:4], "--provider-backend", "docker"), append(args[:7:7], "ssh"), {"workflow", "docker-cleanup", "--container", "short", "--operation", "W"}} {
		if code, _ := runDB(t, db, bad...); code != ExitUsage {
			t.Fatal(bad, code)
		}
	}
	dispatch := func(op, backend string, extra ...string) (int, Envelope) {
		return runDB(t, db, append([]string{"workflow", op, "--profile", profile, "--spec", spec, "--provider", path, "--provider-backend", backend, "--session", "one"}, extra...)...)
	}
	when := []string{"--at", "2025-01-01T00:00:00Z", "--budget-nusd", "10", "--reserve-nusd", "7"}
	if code, _ = dispatch("schedule", "docker", when...); code != ExitBlocked {
		t.Fatal("local policy transferred", code)
	}
	write(docker.Fingerprint())
	if code, env = dispatch("schedule", "docker", when...); code != 0 {
		t.Fatal(env.Error)
	}
	if code, _ = dispatch("tick", "local"); code == 0 {
		t.Fatal("backend substitution")
	}
	if os.Getenv("ORCH_VERIFY_DOCKER") != "1" {
		return
	}
	if code, env = dispatch("tick", "docker"); code != 0 {
		t.Fatal(code, env.Error)
	}
	if code, env = runDB(t, db, "workflow", "status", "--session", "one"); code != 0 {
		t.Fatal(env.Error)
	}
	d := resultMap(t, env)
	if d["state"] != "verified" || d["budget"].(map[string]any)["held_nusd"] != float64(7) {
		t.Fatal(d)
	}
	if code, _ = dispatch("run", "docker"); code == 0 {
		t.Fatal("duplicate launch")
	}
}
