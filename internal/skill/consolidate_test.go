package skill

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConsolidate(t *testing.T) {
	root := t.TempDir()
	first := sample(t)
	second := filepath.Join(t.TempDir(), "farewell")
	write(t, second, "SKILL.md", strings.Replace(example, "name: greet", "name: farewell", 1)+"Say goodbye.")
	for _, dir := range []string{first, second} {
		write(t, dir, "references/demo.txt", "hello {{input}}")
	}
	write(t, second, "references/bye.txt", "bye {{input}}")
	install := func(name, path string) Preview {
		return apply(t, Request{Profile: root, Name: name, Action: "install", Source: path})
	}
	original := install("greet", first)
	other := install("farewell", second)
	suite := Suite{Version: "1", Cases: []Case{{"references/demo.txt", "A", "hello A"}, {"references/bye.txt", "B", "bye B"}}}
	merge := Request{Profile: root, Name: "greet", Action: "consolidate", Peer: "farewell", Suite: suite}
	archive := Request{Profile: root, Name: "farewell", Action: "archive", Peer: "greet"}
	refuse := func(r Request) {
		t.Helper()
		if _, err := Change(r); !errors.Is(err, ErrConflict) {
			t.Fatal(r.Action, err)
		}
	}
	refuse(archive)
	bad := merge
	bad.Suite.Cases = suite.Cases[1:]
	refuse(bad)
	preview, err := Change(merge)
	if err != nil {
		t.Fatal(err)
	}
	control := func(action string) Preview { return apply(t, Request{Profile: root, Name: "farewell", Action: action}) }
	control("lock")
	refuse(merge)
	control("unlock")
	stale := merge
	stale.Approval = preview.Approval
	refuse(stale)
	done := apply(t, merge)
	pkg, err := Inspect(filepath.Join(root, "skills", "greet"))
	if err != nil || !strings.Contains(pkg.Instructions(), "Say goodbye.") || pkg.Digest != done.After || !exercise(2, "merged", pkg, suite.Cases[1]).Verified {
		t.Fatal(pkg, err)
	}
	if _, err := Inspect(filepath.Join(root, "skills", "farewell")); err != nil {
		t.Fatal(err)
	}
	saved := apply(t, archive)
	history, err := History(root, "farewell")
	if err != nil || saved.Disabled != other.After || history[len(history)-1].ApprovalDigest != saved.Approval || saved.SuiteDigest != done.SuiteDigest || saved.SuiteDigest == "" {
		t.Fatal(history, err)
	}
	if control("enable").After != other.After {
		t.Fatal("bad recovery")
	}
	refuse(archive)
	apply(t, Request{Profile: root, Name: "greet", Action: "restore", Version: original.After})
	refuse(archive)
}

func TestConsolidateConflicts(t *testing.T) {
	for _, failure := range []string{"different", "directory", "script", "prerequisite", "executable"} {
		t.Run(failure, func(t *testing.T) {
			first, second := sample(t), sample(t)
			switch failure {
			case "different":
				write(t, second, "references/demo.txt", "different")
			case "directory":
				write(t, first, "references/a", "file")
				write(t, second, "references/a/b", "child")
			case "script":
				write(t, second, "scripts/run.sh", "true")
			case "prerequisite":
				write(t, second, "SKILL.md", strings.Replace(example, "[sh]", "[other]", 1))
			case "executable":
				write(t, second, "references/tool", "true")
				if err := os.Chmod(filepath.Join(second, "references/tool"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			a, err := Inspect(first)
			if err != nil {
				t.Fatal(err)
			}
			b, err := Inspect(second)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := combine(a, b); !errors.Is(err, ErrConflict) {
				t.Fatal(err)
			}
		})
	}
}
