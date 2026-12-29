package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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

func TestIntegrationRecoveryCLI(t *testing.T) {
	if os.Getenv("ORCH_VERIFY_ISOLATION") != "1" {
		t.Skip("requires Bubblewrap")
	}
	repo := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		c := exec.Command("git", args...)
		c.Dir = repo
		c.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + c.Dir, "GIT_CONFIG_NOSYSTEM=1"}
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("%v %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(repo, path), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q", "-b", "main")
	git("config", "user.email", "test@example.org")
	git("config", "user.name", "Test")
	write("check.sh", "test -f a && test -f b\n")
	git("add", "check.sh")
	git("commit", "-qm", "base")
	base := git("rev-parse", "HEAD")
	for _, task := range []string{"a", "b"} {
		git("switch", "-qc", task, base)
		write(task, task)
		git("add", task)
		git("commit", "-qm", task)
	}
	git("switch", "-q", "main")
	plan := fmt.Sprintf(`{"version":1,"id":"case","repo":%q,"base":%q,"check":"check.sh","changes":[{"task":"a","commit":%q,"paths":["a"]},{"task":"b","commit":%q,"paths":["b"]}]}`, repo, base, git("rev-parse", "a"), git("rev-parse", "b"))
	write("plan", plan)
	run := func(want int, action string, args ...string) map[string]any {
		t.Helper()
		code, env := runDB(t, dbPath(t), append([]string{"integration", action, "--plan", filepath.Join(repo, "plan")}, args...)...)
		if code != want {
			t.Fatal(action, code, env.Error)
		}
		if code != 0 {
			return nil
		}
		return resultMap(t, env)
	}
	token := run(0, "preview")["Token"].(string)
	status := func(state, tip, merged string) {
		t.Helper()
		got := run(0, "status")
		if got["state"] != state || got["tip"] != tip || got["integration"] != merged || got["plan"] != token {
			t.Fatal(got)
		}
	}
	status("unpublished", "", "")
	write("plan", strings.Replace(plan, `"id":"case"`, `"id":"case.lock"`, 1))
	run(ExitBlocked, "status")
	write("plan", plan)
	ref := "refs/orch/integrations/case"
	git("symbolic-ref", ref, "refs/orch/missing")
	run(ExitBlocked, "status")
	run(ExitBlocked, "apply", "--approve", token)
	git("symbolic-ref", "--delete", ref)
	run(0, "apply", "--approve", token)
	merged := git("rev-parse", ref)
	status("applied", merged, merged)
	git("update-ref", "refs/orch/alias", merged)
	git("symbolic-ref", ref, "refs/orch/alias")
	run(ExitBlocked, "status")
	run(ExitBlocked, "verify", "--expect", merged)
	run(ExitBlocked, "rollback", "--expect", merged)
	git("update-ref", "--no-deref", ref, merged)
	run(0, "rollback", "--expect", merged)
	restored := git("rev-parse", ref)
	status("rolled_back", restored, merged)
	write("plan", strings.Replace(plan, `"task":"a"`, `"task":"changed"`, 1))
	run(ExitBlocked, "status")
	write("plan", plan)
	fake := git("commit-tree", base+"^{tree}", "-p", merged, "-m", "unrelated commit")
	git("update-ref", ref, fake, restored)
	run(ExitBlocked, "status")
	if git("rev-parse", ref) != fake || git("rev-parse", "HEAD") != base {
		t.Fatal("inspection changed refs")
	}
}
