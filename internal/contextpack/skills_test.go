package contextpack

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSkills(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"dispatch", "billing", "release"} {
		dir := filepath.Join(root, name)
		if e := os.Mkdir(dir, 0700); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: "+name+"\ndescription: "+name+" conventions\n---\nUse exact units.\n"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	in, e := Skills(root, "Release dispatch", 1)
	if e != nil || len(in) != 1 || in[0].ID != "skill-dispatch" || !strings.Contains(in[0].Body, "exact units") {
		t.Fatal(in, e)
	}
	in, e = Skills(root, "oranges", 2)
	if e != nil || len(in) != 0 {
		t.Fatal(in, e)
	}
}

func TestSkillDiscovery(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"alpha", "beta", "gamma", "unrelated"} {
		dir := filepath.Join(root, name)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: "+name+"\ndescription: "+name+" conventions\n---\nUse exact units.\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	expected := []string{"skill-alpha", "skill-beta", "skill-absent", "skill-gamma"}
	in, reason, err := DiscoverSkills(root, "alpha gamma", 1, expected)
	if err != nil || len(in) != 1 || in[0].ID != "skill-alpha" || len(reason) != 4 || reason["skill-alpha"] != "selected" || reason["skill-gamma"] != "rank_limit" || reason["skill-absent"] != "missing" || reason["skill-beta"] != "no_match" {
		t.Fatal(in, reason, err)
	}
}
