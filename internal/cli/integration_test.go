package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIntegrationPlanCLI(t *testing.T) {
	p := filepath.Join(t.TempDir(), "plan")
	if e := os.WriteFile(p, []byte(`{"version":1,"id":"demo","repo":"/missing","base":"unreviewed"}`), 0600); e != nil {
		t.Fatal(e)
	}
	code, env := runDB(t, dbPath(t), "integration", "preview", "--plan", p)
	if code != ExitBlocked || env.Error.Kind != "integration" {
		t.Fatal(code, env.Error)
	}
	if e := os.WriteFile(p, []byte(`{"version":1,"unexpected":true}`), 0600); e != nil {
		t.Fatal(e)
	}
	code, _ = runDB(t, dbPath(t), "integration", "preview", "--plan", p)
	if code != ExitUsage {
		t.Fatal(code)
	}
}
