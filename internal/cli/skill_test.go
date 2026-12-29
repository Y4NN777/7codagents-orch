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

func TestSkillProfile(t *testing.T) {
	profile := t.TempDir()
	src := filepath.Join(skillFixture(t), "greet")
	args := []string{"install", "--profile", profile, "--name", "greet", "--source", src}
	preview := resultMap(t, skillCall(t, 0, args...))
	if preview["applied"] != false {
		t.Fatal("side effect during preview")
	}
	approval := preview["approval"].(string)
	skillCall(t, ExitBlocked, append(args, "--approve", "stale")...)
	done := resultMap(t, skillCall(t, 0, append(args, "--approve", approval)...))
	if done["applied"] != true {
		t.Fatal(done)
	}
	skillCall(t, ExitBlocked, append(args, "--approve", approval)...)
	skillCall(t, 0, "load", "--root", "user="+filepath.Join(profile, "skills"), "--name", "greet")
	skillCall(t, 0, "history", "--profile", profile, "--name", "greet")
	remove := []string{"remove", "--profile", profile, "--name", "greet"}
	approval = resultMap(t, skillCall(t, 0, remove...))["approval"].(string)
	skillCall(t, 0, append(remove, "--approve", approval)...)
	skillCall(t, ExitFailed, "load", "--root", "user="+filepath.Join(profile, "skills"), "--name", "greet")
}

func TestSkillTransfer(t *testing.T) {
	first := filepath.Join(t.TempDir(), ".claude")
	second := filepath.Join(t.TempDir(), ".agents")
	for _, dir := range []string{first, second} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	change := func(args ...string) map[string]any {
		t.Helper()
		p := resultMap(t, skillCall(t, 0, args...))
		return resultMap(t, skillCall(t, 0, append(args, "--approve", p["approval"].(string))...))
	}
	initial := change("install", "--profile", first, "--name", "greet", "--source", filepath.Join(skillFixture(t), "greet"))
	dest := t.TempDir()
	args := []string{"export", "--profile", first, "--name", "greet", "--to", dest}
	change(args...)
	skillCall(t, ExitBlocked, args...)
	preview := []string{"install", "--profile", second, "--name", "greet", "--source", filepath.Join(dest, "greet")}
	imported := change(preview...)
	if imported["after"] != initial["after"] {
		t.Fatal("transfer changed bytes")
	}
	change("lock", "--profile", second, "--name", "greet")
	skillCall(t, ExitBlocked, "remove", "--profile", second, "--name", "greet")
	change("disable", "--profile", first, "--name", "greet")
	skillCall(t, ExitFailed, "load", "--root", "user="+filepath.Join(first, "skills"), "--name", "greet")
	skillCall(t, 0, "load", "--root", "user="+filepath.Join(second, "skills"), "--name", "greet", "--file", "references/sample.txt")
}

func TestSkillPrerequisites(t *testing.T) {
	root := skillFixture(t)
	file := filepath.Join(root, "greet", "SKILL.md")
	if err := os.WriteFile(file, []byte("---\nname: greet\ndescription: Hello\nmetadata:\n  env: [ORCH_SAMPLE_SETUP]\n---\nHello"), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"doctor", "--root", "project=" + root, "--name", "greet"}
	t.Setenv("ORCH_SAMPLE_SETUP", "")
	skillCall(t, ExitUnsupported, args...)
	t.Setenv("ORCH_SAMPLE_SETUP", "sensitive-fixture-value")
	e := skillCall(t, 0, args...)
	b, _ := json.Marshal(e)
	if strings.Contains(string(b), "sensitive-fixture-value") {
		t.Fatal("configuration leaked")
	}
	writeInvalid := filepath.Join(root, "bad")
	if err := os.Mkdir(writeInvalid, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(writeInvalid, "SKILL.md"), []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	skillCall(t, 0, args...)
}

func TestSkillEvaluation(t *testing.T) {
	old, next := filepath.Join(skillFixture(t), "greet"), filepath.Join(skillFixture(t), "greet")
	profile := t.TempDir()
	if err := os.WriteFile(filepath.Join(next, "references", "sample.txt"), []byte("hello {{input}}"), 0600); err != nil {
		t.Fatal(err)
	}
	suite := filepath.Join(t.TempDir(), "cases.json")
	save := func(want string) {
		if err := os.WriteFile(suite, []byte(`{"schema_version":"1","cases":[{"resource":"references/sample.txt","input":"Ada","expected":"`+want+`"}]}`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	save("hello Ada")
	eval := []string{"evaluate", "--previous", old, "--candidate", next, "--suite", suite}
	report := resultMap(t, skillCall(t, 0, eval...))
	if report["eligible_for_review"] != true {
		t.Fatal(report)
	}
	preview := func(args ...string) string { return resultMap(t, skillCall(t, 0, args...))["approval"].(string) }
	install := []string{"install", "--name", "greet", "--profile", profile, "--source", old}
	skillCall(t, 0, append(install, "--approve", preview(install...))...)
	promote := []string{"promote", "--name", "greet", "--profile", profile, "--source", next, "--suite", suite, "--evidence", "M-1"}
	token := preview(promote...)
	save("wrong")
	skillCall(t, ExitBlocked, append(promote, "--approve", token)...)
	save("hello Ada")
	skillCall(t, 0, append(promote, "--approve", token)...)
	restore := []string{"restore", "--name", "greet", "--profile", profile, "--digest", report["previous_digest"].(string)}
	skillCall(t, 0, append(restore, "--approve", preview(restore...))...)
	if data, err := os.ReadFile(filepath.Join(profile, "skills", "greet", "references", "sample.txt")); err != nil || string(data) != "selected" {
		t.Fatal(err, string(data))
	}
}

func TestSkillConsolidateCLI(t *testing.T) {
	profile := t.TempDir()
	apply := func(args ...string) map[string]any {
		t.Helper()
		preview := resultMap(t, skillCall(t, 0, args...))
		if preview["applied"] != false {
			t.Fatal(preview)
		}
		done := resultMap(t, skillCall(t, 0, append(args, "--approve", preview["approval"].(string))...))
		if done["approval_digest"] != preview["approval"] || done["applied"] != true {
			t.Fatal(done)
		}
		return done
	}
	put := func(p, s string) {
		t.Helper()
		if err := os.WriteFile(p, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"greet", "farewell"} {
		dir := filepath.Join(t.TempDir(), name)
		if err := os.MkdirAll(filepath.Join(dir, "references"), 0700); err != nil {
			t.Fatal(err)
		}
		put(filepath.Join(dir, "SKILL.md"), "---\nname: "+name+"\ndescription: words\n---\n"+name)
		put(filepath.Join(dir, "references", "common"), "hi {{input}}")
		if name == "farewell" {
			put(filepath.Join(dir, "references", "exit"), "bye {{input}}")
		}
		apply("install", "--profile", profile, "--name", name, "--source", dir)
	}
	suite := filepath.Join(t.TempDir(), "cases.json")
	put(suite, `{"schema_version":"1","cases":[{"resource":"references/common","input":"A","expected":"hi A"},{"resource":"references/exit","input":"B","expected":"bye B"}]}`)
	merge := apply("consolidate", "--profile", profile, "--name", "greet", "--from", "farewell", "--suite", suite)
	if merge["comparison"].(map[string]any)["gains"] != float64(1) {
		t.Fatal(merge)
	}
	archive := apply("archive", "--profile", profile, "--name", "farewell", "--into", "greet")
	if archive["peer_digest"] != merge["after"] || archive["disabled"] != merge["peer_digest"] {
		t.Fatal(archive)
	}
	apply("enable", "--profile", profile, "--name", "farewell")
	apply("restore", "--profile", profile, "--name", "greet", "--digest", merge["before"].(string))
}
