package contextpack

import (
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProfiles(t *testing.T) {
	root := t.TempDir()
	write := func(name, s string) {
		if e := os.WriteFile(filepath.Join(root, name), []byte(s), 0600); e != nil {
			t.Fatal(e)
		}
	}
	write("engineer.md", "French")
	write("project.md", "release")
	o := Options{Scope: "project", Budget: 4096, Format: "auto"}
	var c Cache
	m := mission.Mission{ID: "M", Goal: sample().Goal}
	render := func() Result {
		inputs, e := Profiles(root)
		if e != nil {
			t.Fatal(e)
		}
		o.Inputs = inputs
		r, e := c.Compile(m, nil, o)
		if e != nil {
			t.Fatal(e)
		}
		return r
	}
	a := render()
	if len(a.Inputs) != 2 || !strings.Contains(a.Text, "French") || !strings.Contains(a.Text, "release") {
		t.Fatal(a)
	}
	write("project.md", "rollout")
	if render().Digest == a.Digest {
		t.Fatal("stale cache")
	}
	if e := os.Remove(filepath.Join(root, "project.md")); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink("engineer.md", filepath.Join(root, "project.md")); e != nil {
		t.Fatal(e)
	}
	if _, e := Profiles(root); e == nil {
		t.Fatal("symlink")
	}
}
