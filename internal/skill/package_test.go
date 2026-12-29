package skill

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const example = "---\nname: greet\ndescription: |\n  A greeting\n  for tests\nmetadata:\n  version: '1'\n  tags: [demo, bash]\n  tools: [sh]\n---\nRead the example.\n"

func write(t *testing.T, root, name, text string) {
	t.Helper()
	p := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}
func sample(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "greet")
	write(t, root, "SKILL.md", example)
	write(t, root, "references/demo.txt", "hello")
	return root
}
func TestSnapshot(t *testing.T) {
	root := sample(t)
	a, err := Inspect(root)
	if err != nil || a.Name != "greet" || len(a.Files) != 2 || a.Description != "A greeting\nfor tests" || a.Version != "1" {
		t.Fatal(a, err)
	}
	b, err := Inspect(root)
	if err != nil || a.Digest != b.Digest {
		t.Fatal(b, err)
	}
	write(t, root, "references/demo.txt", "changed")
	c, err := Inspect(root)
	if err != nil || a.Digest == c.Digest {
		t.Fatal("missed resource change", err)
	}
	if err := os.Chmod(filepath.Join(root, "references/demo.txt"), 0700); err != nil {
		t.Fatal(err)
	}
	d, err := Inspect(root)
	if err != nil || c.Digest == d.Digest {
		t.Fatal("missed executable bit", err)
	}
}
func TestInvalidPackage(t *testing.T) {
	root := sample(t)
	for _, s := range []string{"", strings.Replace(example, "name: greet", "name: other", 1), strings.Replace(example, "name: greet", "name: ../bad", 1), strings.Replace(example, "name: greet", "name: greet\nname: greet", 1), strings.Replace(example, "description: |", "missing: |", 1), example[:len(example)-20], example + strings.Repeat("x", maxFile)} {
		write(t, root, "SKILL.md", s)
		if _, err := Inspect(root); err == nil {
			t.Fatal("accepted invalid package")
		}
	}
	write(t, root, "SKILL.md", example)
	if err := os.Symlink(t.TempDir(), filepath.Join(root, "assets")); err != nil {
		t.Fatal(err)
	}
	if _, err := Inspect(root); err == nil {
		t.Fatal("symlink accepted")
	}
}

func TestPackageBounds(t *testing.T) {
	t.Run("hard link", func(t *testing.T) {
		root, other := sample(t), t.TempDir()
		write(t, other, "private", "outside")
		if err := os.Link(filepath.Join(other, "private"), filepath.Join(root, "shared")); err != nil {
			t.Fatal(err)
		}
		if _, err := Inspect(root); err == nil {
			t.Fatal("accepted multiply linked file")
		}
	})
	t.Run("empty instructions", func(t *testing.T) {
		root := sample(t)
		write(t, root, "SKILL.md", "---\nname: greet\ndescription: test\n---\n  \n")
		if _, err := Inspect(root); err == nil {
			t.Fatal("accepted empty instructions")
		}
	})
	t.Run("entry count", func(t *testing.T) {
		root := sample(t)
		for i := 0; i < maxEntries; i++ {
			write(t, root, fmt.Sprint(i), "x")
		}
		if _, err := Inspect(root); err == nil {
			t.Fatal("accepted excessive entries")
		}
	})
}
