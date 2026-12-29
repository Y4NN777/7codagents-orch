package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func governed(t *testing.T, db, root, rules string, extra ...string) {
	t.Helper()
	path := filepath.Join(root, "policy.json")
	data := fmt.Sprintf(`{"version":1,"workspace_root":%q,"timeout_seconds":10,"max_attempts":1,"rules":[%s]}`, root, rules)
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"mission", "create", "--id", "M-001", "--goal", "hello", "--criterion", "C:hello", "--policy", path}
	if c, e := runDB(t, db, append(args, extra...)...); c != ExitOK {
		t.Fatalf("create %+v", e.Error)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if c, e := runDB(t, db, "mission", "transition", "--id", "M-001", "--to", "Ready", "--expect", "1"); c != ExitOK {
		t.Fatal(e.Error)
	}
}
func TestGovernedLaunch(t *testing.T) {
	root, db, src := t.TempDir(), dbPath(t), newSource(t)
	governed(t, db, root, `{"actor":"operator","action":"launch","resource":"local","effect":"approve"}`)
	ws := filepath.Join(root, "ws")
	args := []string{"mission", "run", "--id", "M-001", "--source", src, "--workspace", ws, "--timeout", "5s"}
	challenge := func(auth string) string {
		c, e := runDB(t, db, append(args, "--authorize", auth, "--", "true")...)
		if c != ExitBlocked || e.Error.Kind != "approval_required" {
			t.Fatal(c, e.Error)
		}
		if _, err := os.Stat(ws); !os.IsNotExist(err) {
			t.Fatal("workspace created")
		}
		_, d, ok := strings.Cut(e.Error.Message, "--authorize ")
		if !ok {
			t.Fatal(e.Error)
		}
		return d
	}
	d := challenge("")
	if err := os.WriteFile(filepath.Join(src, "input.txt"), []byte("change"), 0600); err != nil {
		t.Fatal(err)
	}
	next := challenge(d)
	if next == d {
		t.Fatal("reused approval")
	}
	if c, e := runDB(t, db, append(args, "--authorize", next, "--", "true")...); c != ExitOK {
		t.Fatal(c, e.Error)
	}
	for _, a := range [][]string{{"mission", "verify", "--id", "M-001", "--expect", "4"}, {"mission", "approve", "--id", "M-001", "--expect", "4", "--receipt", "x"}, append(args, "--workspace", ws+"2", "--", "true")} {
		if c, e := runDB(t, db, a...); c != ExitBlocked || e.Error.Kind != "policy_denied" {
			t.Fatal(a, c, e.Error)
		}
	}
}

func TestAmbiguousPolicyInput(t *testing.T) {
	for _, args := range [][]string{{"--policy", ""}, {"--policy", "missing", "--policy", ""}} {
		if code, _ := runDB(t, dbPath(t), append([]string{"mission", "create", "--id", "M", "--goal", "goal", "--criterion", "C:test"}, args...)...); code != ExitUsage {
			t.Errorf("accepted %q", args)
		}
	}
	root, db := t.TempDir(), dbPath(t)
	governed(t, db, root, `{"actor":"operator","action":"launch","resource":"local","effect":"approve"}`)
	code, e := runDB(t, db, "mission", "run", "--id", "M-001", "--source", newSource(t), "--workspace", filepath.Join(root, "ws"), "--timeout", "1s", "--", "echo", string([]byte{0xff}))
	if code != ExitBlocked || e.Error.Kind != "policy_denied" {
		t.Errorf("lossy argument: %d %+v", code, e.Error)
	}
}
