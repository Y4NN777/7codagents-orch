package coordination

import (
	"crypto/sha256"
	"fmt"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"os"
	"path/filepath"
	"testing"
)

func fixture(t *testing.T, root, id, out, script, want string) mission.Task {
	t.Helper()
	body := []byte(script)
	if err := os.MkdirAll(filepath.Join(root, "tasks"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "tasks", id+".sh"), body, 0600); err != nil {
		t.Fatal(err)
	}
	return mission.Task{ID: id, State: "Pending", ContractDigest: fmt.Sprintf("v1:%s:%x:%x", out, sha256.Sum256(body), sha256.Sum256([]byte(want)))}
}
func TestPlan(t *testing.T) {
	root := t.TempDir()
	a := fixture(t, root, "a", "one", "printf A", "A")
	b := fixture(t, root, "b", "two", "cat one", "A")
	tasks := []mission.Task{a, b}
	deps := []mission.Dependency{{TaskID: "b", PrerequisiteID: "a", RequiredOutput: "one"}}
	if _, err := Compile(root, tasks, deps, 2); err != nil {
		t.Fatal(err)
	}
	for _, limit := range []int{0, 9} {
		if _, err := Compile(root, tasks, deps, limit); err == nil {
			t.Fatal("unbounded")
		}
	}
	deps[0].RequiredOutput = "different"
	if _, err := Compile(root, tasks, deps, 2); err == nil {
		t.Fatal("wrong output")
	}
	for _, out := range []string{"one", "../escape", ".git", "a/b"} {
		c := fixture(t, root, "c", out, "true", "")
		if _, err := Compile(root, []mission.Task{a, c}, nil, 2); err == nil {
			t.Fatal(out)
		}
	}
	fixture(t, root, "a", "one", "different", "")
	if _, err := Compile(root, tasks, nil, 2); err == nil {
		t.Fatal("stale script")
	}
}
