package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func skillFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "greet")
	if err := os.MkdirAll(filepath.Join(dir, "references"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{
		"SKILL.md":              "---\nname: greet\ndescription: Say hello\nmetadata:\n  tools: [orch-unavailable-fixture-tool]\n  tags: [demo]\n---\nBody only",
		"references/sample.txt": "selected",
		"references/other.txt":  "unrequested",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}
func skillCall(t *testing.T, want int, args ...string) Envelope {
	t.Helper()
	code, e, _ := run(t, append([]string{"--json", "skill"}, args...)...)
	if code != want {
		t.Fatalf("%v: code %d error %+v", args, code, e.Error)
	}
	return e
}
func TestSkillDiscovery(t *testing.T) {
	root := skillFixture(t)
	other := skillFixture(t)
	key := "project=" + root
	extra := "user=" + other
	if err := os.Symlink(t.TempDir(), filepath.Join(root, "greet", "unread")); err != nil {
		t.Fatal(err)
	}
	list := skillCall(t, 0, "list", "--root", key, "--root", extra, "--query", "DEMO")
	data, _ := json.Marshal(list.Result)
	if strings.Contains(string(data), "Body only") || strings.Count(string(data), `"name":"greet"`) != 2 {
		t.Fatal(string(data))
	}
	skillCall(t, ExitBlocked, "inspect", "--root", key, "--name", "greet")
	if err := os.Remove(filepath.Join(root, "greet", "unread")); err != nil {
		t.Fatal(err)
	}
	skillCall(t, 0, "inspect", "--root", key, "--name", "greet")
	skillCall(t, ExitBlocked, "load", "--root", key, "--root", extra, "--name", "greet")
	skillCall(t, ExitFailed, "load", "--root", key, "--name", "unknown")
	skillCall(t, ExitBlocked, "load", "--root", key, "--name", "greet", "--file", "../other")
	skillCall(t, ExitUnsupported, "doctor", "--root", key, "--name", "greet")
	args := []string{"load", "--root", key, "--name", "greet", "--file", "references/sample.txt"}
	first := skillCall(t, 0, args...)
	data, _ = json.Marshal(first.Result)
	if !strings.Contains(string(data), "Body only") || !strings.Contains(string(data), "selected") || strings.Contains(string(data), "unrequested") {
		t.Fatal(string(data))
	}
	args = append(args, "--if-digest", resultMap(t, first)["digest"].(string))
	if resultMap(t, skillCall(t, 0, args...))["unchanged"] != true {
		t.Fatal("no cache hit")
	}
	if err := os.WriteFile(filepath.Join(root, "greet", "references/sample.txt"), []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	if resultMap(t, skillCall(t, 0, args...))["unchanged"] != false {
		t.Fatal("missed update")
	}
}
