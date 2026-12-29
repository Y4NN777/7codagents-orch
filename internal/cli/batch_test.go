package cli

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Y4NN777/7codagents-orch/internal/store"
)

func TestBatchMission(t *testing.T)       { checkBatchMission(t, "raw") }
func TestBatchMissionBundle(t *testing.T) { checkBatchMission(t, "bundle") }
func TestBatchMissionEdits(t *testing.T)  { checkBatchMission(t, "edits") }
func checkBatchMission(t *testing.T, format string) {
	if os.Getenv("ORCH_VERIFY_ISOLATION") != "1" {
		t.Skip("requires bubblewrap")
	}
	db, root, src := dbPath(t), t.TempDir(), newSource(t)
	check := "test \"$(cat results/both)\" = AB\n"
	consumer, output := "cat one two", "AB"
	if format != "raw" {
		output = `{"version":1,"files":[{"path":"c","data":"QUI="},{"path":"lib/extra","data":"QkE="}]}`
		if format == "edits" {
			// Git blob IDs for the base files containing AB and old.
			output = `{"version":2,"files":[{"path":"c","before":"100644:dfc91791b27b2441e7dc868457eef08a19f59611","mode":"100755","data":"QUI="},{"path":"obsolete","before":"100644:489ce0f857e7634a0eb9f328265a3e91fad49f61","mode":"delete","data":null},{"path":"empty","before":"absent","mode":"100644","data":""}]}`
		}
		consumer = "test \"$(cat one two)\" = AB && printf '%s' '" + output + "'"
		check = "test \"$(cat results/both)\" = '" + output + "'\n"
	}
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
	add("C", "both", consumer, output, "--needs", "A=one", "--needs", "B=two")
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
	evidence := call("trace", "--id", "M-001")["receipts"].([]any)[0].(map[string]any)
	afterEdit := batchIntegration(t, db, r["receipt_id"].(string), evidence["artifact"].(map[string]any)["digest"].(string), format)
	if err := os.WriteFile(filepath.Join(root, "ws", "results", "both"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	trace("stale")
	afterEdit()
}

func batchIntegration(t *testing.T, db, receipt, digest string, format string) func() {
	t.Helper()
	repo := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		c := exec.Command("git", args...)
		c.Dir = repo
		c.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + c.Dir, "GIT_CONFIG_NOSYSTEM=1"}
		out, e := c.CombinedOutput()
		if e != nil {
			t.Fatal(args, e, string(out))
		}
		return strings.TrimSpace(string(out))
	}
	write := func(name, text string) {
		t.Helper()
		if e := os.WriteFile(filepath.Join(repo, name), []byte(text), 0600); e != nil {
			t.Fatal(e)
		}
	}
	git("init", "-q", "-b", "main")
	git("config", "user.name", "Test")
	git("config", "user.email", "test@example.org")
	test := "test \"$(cat a b)\" = \"$(cat c)\""
	if format == "bundle" {
		test += " && test \"$(cat b a)\" = \"$(cat lib/extra)\""
	}
	if format == "edits" {
		write("c", "AB")
		write("obsolete", "old")
		git("add", "c", "obsolete")
		test += " && test -x c && test ! -e obsolete && test -f empty && test ! -s empty && test ! -x empty"
	}
	write("test.sh", test+"\n")
	git("add", "test.sh")
	git("commit", "-qm", "base")
	base := git("rev-parse", "HEAD")
	changes := []map[string]any{}
	for _, path := range []string{"a", "b", "c"} {
		changes = append(changes, map[string]any{"task": strings.ToUpper(path), "paths": []string{path}})
	}
	if format == "bundle" {
		changes[2]["paths"] = []string{"c", "lib/extra"}
	}
	if format == "edits" {
		changes[2]["paths"] = []string{"c", "obsolete", "empty"}
		changes[2]["format"] = "bundle-v2"
	}
	batch := map[string]string{"mission": "M-001", "receipt": receipt, "artifact": digest}
	plan := map[string]any{"version": 2, "repo": repo, "id": "batch", "base": base, "check": "test.sh", "changes": changes, "batch": batch}
	run := func(want int, action string, args ...string) map[string]any {
		t.Helper()
		raw, e := json.Marshal(plan)
		if e != nil {
			t.Fatal(e)
		}
		write("plan", string(raw))
		code, env := runDB(t, db, append([]string{"integration", action, "--plan", filepath.Join(repo, "plan")}, args...)...)
		if code != want {
			t.Fatal(action, code, env.Error)
		}
		if code != 0 {
			return nil
		}
		return resultMap(t, env)
	}
	plan = run(0, "prepare")["plan"].(map[string]any)
	if git("rev-parse", "HEAD") != base || git("status", "--porcelain") != "?? plan" || git("for-each-ref", "refs/orch") != "" {
		t.Fatal("prepare changed checkout")
	}
	binding := plan["batch"].(map[string]any)
	entries := plan["Changes"].([]any)
	left, right := entries[0].(map[string]any), entries[1].(map[string]any)
	preview := run(0, "preview")
	token := preview["Token"].(string)
	if format == "edits" {
		if len(preview["Edits"].([]any)) != 3 {
			t.Fatal(preview)
		}
		code, out, _ := runHuman(t, db, "integration", "preview", "--plan", filepath.Join(repo, "plan"))
		if code != 0 || !strings.Contains(out, `delete  C  "obsolete"`) || !strings.Contains(out, `chmod  C  "c"`) || !strings.Contains(out, `add  C  "empty"`) || !strings.Contains(out, token) {
			t.Fatal("unclear edit preview", out)
		}
		last := entries[2].(map[string]any)
		last["format"] = "bundle-v1"
		run(ExitBlocked, "apply", "--approve", token)
		last["format"] = "bundle-v2"
	}
	binding["receipt"] = "M-001-000001"
	run(ExitBlocked, "preview")
	binding["receipt"] = receipt
	left["Task"], right["Task"] = "B", "A"
	run(ExitBlocked, "preview")
	left["Task"], right["Task"] = "A", "B"
	if format == "raw" {
		t.Run("rollback during evidence refresh", func(t *testing.T) {
			plan["ID"] = "verification-race"
			defer func() { plan["ID"] = "batch" }()
			approval := run(0, "preview")["Token"].(string)
			tip := run(0, "apply", "--approve", approval)["Commit"].(string)
			opens := 0
			open := func() (store.Store, error) {
				opens++
				if opens == 2 {
					// The isolated check passed. Roll back before the final
					// batch evidence read completes, without changing SQLite.
					run(0, "rollback", "--expect", tip)
				}
				return (&App{DBPath: db}).openStore()
			}
			out, err := integrationCommand(open, []string{"verify", "--plan", filepath.Join(repo, "plan"), "--expect", tip})
			if opens != 2 || run(0, "status")["state"] != "rolled_back" {
				t.Fatal("rollback was not exercised")
			}
			if blocked, ok := err.(*codedError); !ok || blocked.code != ExitBlocked || out != nil {
				t.Fatalf("verification returned a stale receipt: %v, %v", out, err)
			}
		})
	}
	merged := run(0, "apply", "--approve", token)["Commit"].(string)
	run(0, "verify", "--expect", merged)
	if format == "bundle" && git("show", merged+":lib/extra") != "BA" {
		t.Fatal("missing second output")
	}
	if format == "edits" {
		if git("ls-tree", merged, "obsolete") != "" || !strings.HasPrefix(git("ls-tree", merged, "c"), "100755 blob ") || git("cat-file", "-s", merged+":empty") != "0" {
			t.Fatal("incorrect tree")
		}
		for _, item := range entries {
			git("merge-base", "--is-ancestor", item.(map[string]any)["Commit"].(string), merged)
		}
	}
	return func() {
		run(ExitBlocked, "verify", "--expect", merged)
		run(ExitBlocked, "preview")
		run(0, "rollback", "--expect", merged)
		if git("rev-parse", "refs/orch/integrations/batch^{tree}") != git("rev-parse", base+"^{tree}") {
			t.Fatal("rollback tree")
		}
		git("merge-base", "--is-ancestor", merged, "refs/orch/integrations/batch")
		if git("rev-parse", "HEAD") != base || git("status", "--porcelain") != "?? plan" {
			t.Fatal("checkout changed")
		}
		if run(0, "status")["state"] != "rolled_back" {
			t.Fatal("lost rollback")
		}
	}
}
