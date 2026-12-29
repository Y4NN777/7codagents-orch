package contextpack

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGraph(t *testing.T) {
	root := t.TempDir()
	for file, body := range map[string]string{"go.mod": "module demo\n", "main.go": "package main\nimport _ \"demo/routes\"\nfunc main(){}", "routes/x.go": "package routes\nimport _ \"demo/limits\"\nfunc Dispatch(){}", "limits/y.go": "package limits\nimport _ \"demo/routes\"\nconst Quota=17", "other/x.go": "package other"} {
		p := filepath.Join(root, file)
		if e := os.MkdirAll(filepath.Dir(p), 0700); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(p, []byte(body), 0600); e != nil {
			t.Fatal(e)
		}
	}
	in, e := Graph(root, ".")
	if e != nil || !strings.Contains(in.Body, "demo/limits") || !strings.Contains(in.Body, "Dispatch") || !strings.Contains(in.Body, "Quota") || strings.Contains(in.Body, "other") {
		t.Fatal(in, e)
	}
	if _, e := Graph(root, "../"); e == nil {
		t.Fatal("escaped graph")
	}
	if e := os.Symlink(filepath.Join(root, "other"), filepath.Join(root, "link")); e != nil {
		t.Fatal(e)
	}
	if _, e := Graph(root, "link"); e == nil {
		t.Fatal("symlink")
	}
}

func TestGraphNestedModule(t *testing.T) {
	root := t.TempDir()
	for file, body := range map[string]string{
		"go.mod":               "module demo\n",
		"main.go":              "package main\nimport _ \"demo/sub/routes\"\n",
		"sub/go.mod":           "module demo/sub\n",
		"sub/routes/router.go": "package routes\nfunc Dispatch(){}",
	} {
		p := filepath.Join(root, file)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, entry := range []string{".", "sub/routes"} {
		if _, err := Graph(root, entry); err != ErrRequired {
			t.Errorf("entry %q crossed a module boundary, got %v", entry, err)
		}
	}
	if _, err := Graph(filepath.Join(root, "sub"), "routes"); err != nil {
		t.Fatal("explicit nested root", err)
	}
}
