package cli

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBatchMission(t *testing.T) {
	if os.Getenv("ORCH_VERIFY_ISOLATION") != "1" {
		t.Skip("requires bubblewrap")
	}
	db, root, src := dbPath(t), t.TempDir(), newSource(t)
	check := "test \"$(cat results/both)\" = AB\n"
	if err := os.WriteFile(filepath.Join(src, "check.sh"), []byte(check), 0600); err != nil {
		t.Fatal(err)
	}
	rules := `{"actor":"operator","action":"launch","resource":"batch","effect":"allow"},{"actor":"controller","action":"delegate","resource":"isolated-bash","effect":"allow"},{"actor":"operator","action":"verify","resource":"batch","effect":"allow"},{"actor":"operator","action":"approve","resource":"batch","effect":"allow"}`
	governed(t, db, root, rules, "--constraint", fmt.Sprintf("check:C:%x:check.sh", sha256.Sum256([]byte(check))))
	call := func(args ...string) map[string]any {
		t.Helper()
		code, e := runDB(t, db, append([]string{"mission"}, args...)...)
		if code != 0 {
			t.Fatal(args, code, e.Error)
		}
		return resultMap(t, e)
	}
	if err := os.Mkdir(filepath.Join(src, "tasks"), 0700); err != nil {
		t.Fatal(err)
	}
	add := func(id, out, script, want string, needs ...string) {
		if err := os.WriteFile(filepath.Join(src, "tasks", id+".sh"), []byte(script), 0600); err != nil {
			t.Fatal(err)
		}
		args := []string{"task", "add", "--id", "M-001", "--task", id, "--contract", fmt.Sprintf("v1:%s:%x:%x", out, sha256.Sum256([]byte(script)), sha256.Sum256([]byte(want)))}
		call(append(args, needs...)...)
	}
	add("A", "one", "printf A", "A")
	add("B", "two", "printf B", "B")
	add("C", "both", "cat one two", "AB", "--needs", "A=one", "--needs", "B=two")
	call("run", "--host", "batch", "--id", "M-001", "--source", src, "--workspace", filepath.Join(root, "ws"), "--parallel", "2", "--timeout", "10s")
	events := call("events", "--id", "M-001")["events"].([]any)
	verified := map[string]bool{}
	for _, raw := range events {
		e := raw.(map[string]any)
		if e["type"] == "assignment.verified" {
			verified[e["payload"].(map[string]any)["task"].(string)] = true
		}
	}
	if len(verified) != 3 {
		t.Fatal(verified)
	}
	r := call("verify", "--id", "M-001", "--expect", "4")
	call("approve", "--id", "M-001", "--expect", "4", "--receipt", r["receipt_id"].(string))

	trace := func(want string) {
		t.Helper()
		got := call("trace", "--id", "M-001")
		graph := call("graph", "--id", "M-001", "--project", "dispatch", "--format", "turtle")["turtle"].(string)
		for _, term := range []string{"orch:Verification", "orch:Evidence", "mishkan:Task", "mishkan:Decision", "orch:dependsOn", want} {
			if !strings.Contains(graph, term) {
				t.Fatal(term)
			}
		}
		if strings.Contains(graph, root) {
			t.Fatal("path exposed")
		}
		if len(got["assignments"].([]any)) != 3 || len(got["dependencies"].([]any)) != 2 {
			t.Fatal(got)
		}
		record := got["receipts"].([]any)[0].(map[string]any)
		if record["receipt_id"] != r["receipt_id"] || record["content"] != want {
			t.Fatal(record)
		}
	}
	trace("matching")
	if err := os.WriteFile(filepath.Join(root, "ws", "results", "both"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	trace("stale")
}
