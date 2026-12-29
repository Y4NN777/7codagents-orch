package cli

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestProviderWorkflow(t *testing.T) {
	if os.Getenv("ORCH_VERIFY_ISOLATION") != "1" {
		t.Skip("requires bwrap")
	}
	root := t.TempDir()
	save := func(name, data string) string {
		p := filepath.Join(root, name)
		if err := os.WriteFile(p, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	data, err := os.ReadFile("../../providers/reference.sh")
	if err != nil {
		t.Fatal(err)
	}
	script := save("adapter", string(data))
	spec := save("spec", `{"version":1,"id":"mixed","input":"abc","steps":[{"tool":"delegate.uppercase"},{"tool":"direct.sha256"},{"tool":"contains","match":"b5d4045c"}]}`)
	profile := func(action string) string {
		return save("policy", fmt.Sprintf(`{"version":1,"workspace_root":%q,"timeout_seconds":10,"max_attempts":1,"rules":[
 {"actor":"controller","action":%q,"resource":"delegate.uppercase@sha256:%x","effect":"allow"},
 {"actor":"controller","action":"invoke","resource":"direct.sha256@sha256:%x","effect":"allow"},
 {"actor":"controller","action":"invoke","resource":"contains","effect":"allow"}]}`, root, action, sha256.Sum256(data), sha256.Sum256(data)))
	}
	call := func(want int, action string, extra ...string) Envelope {
		t.Helper()
		code, e, _ := run(t, append([]string{"--json", "--db", filepath.Join(root, "db"), "workflow", "run", "--session", "once", "--profile", profile(action), "--spec", spec}, extra...)...)
		if code != want {
			t.Fatal(code, want, e.Error)
		}
		return e
	}
	call(ExitUnsupported, "delegate")
	call(ExitBlocked, "invoke", "--provider", script)
	r := resultMap(t, call(0, "delegate", "--provider", script))
	steps := r["steps"].([]any)
	if len(steps) != 3 || steps[0].(map[string]any)["operation_id"] == steps[1].(map[string]any)["operation_id"] {
		t.Fatal(r)
	}
	call(ExitInconsistent, "delegate", "--provider", script)
	code, status := runDB(t, filepath.Join(root, "db"), "workflow", "status", "--session", "once")
	if code != 0 || resultMap(t, status)["state"] != "verified" {
		t.Fatal(status)
	}
	save("adapter", string(data)+"\n")
	call(ExitBlocked, "delegate", "--provider", script)
}
