package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestWorkflowCLI(t *testing.T) {
	root := t.TempDir()
	write := func(name, data string) string {
		path := filepath.Join(root, name)
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	profile := write("profile.json", fmt.Sprintf(`{"version":1,"max_attempts":1,"timeout_seconds":10,"workspace_root":%q,"rules":[{"actor":"controller","action":"invoke","resource":"contains","effect":"allow"}]}`, root))
	for _, tc := range []struct {
		step string
		exit int
	}{
		{`"tool":"contains","match":"ok"`, ExitOK},
		{`"tool":"contains","match":"fail"`, ExitFailed},
		{`"tool":"excludes","match":"fail"`, ExitBlocked},
		{`"tool":"excludes","tool":"contains","match":"ok"`, ExitUsage},
	} {
		spec := write("workflow.json", `{"version":1,"id":"QA","input":"ok","steps":[{`+tc.step+`}]}`)
		code, e, _ := run(t, "--json", "workflow", "run", "--profile", profile, "--spec", spec)
		if code != tc.exit {
			t.Fatal(tc, code, e.Error)
		}
		if code == ExitFailed && e.Result == nil {
			t.Fatal("missing negative trace")
		}
	}
}

func TestWorkflowCapabilities(t *testing.T) {
	root := t.TempDir()
	profile := filepath.Join(root, "profile.json")
	if err := os.WriteFile(profile, []byte(fmt.Sprintf(`{"version":1,"workspace_root":%q,"timeout_seconds":5,"max_attempts":1,"rules":[{"actor":"controller","action":"invoke","resource":"contains","effect":"allow"}]}`, root)), 0600); err != nil {
		t.Fatal(err)
	}
	code, e, _ := run(t, "--json", "workflow", "capabilities", "--profile", profile)
	if code != 0 {
		t.Fatal(code, e.Error)
	}
	tools := resultMap(t, e)["tools"].(map[string]any)
	if tools["contains"] != "allowed" || tools["replace"] != "denied" || tools["direct.sha256"] != "unconfigured" || tools["browser-dom"] != "denied" {
		t.Fatal(tools)
	}
}
