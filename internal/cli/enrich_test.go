package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnrichedContext(t *testing.T) {
	db := dbPath(t)
	readyCLI(t, db, "M")
	root := t.TempDir()
	for name, text := range map[string]string{"engineer.md": "Concise", "project.md": "Regions", "go.mod": "module demo\n", "main.go": "package main\nfunc Dispatch(){}", "skills/routing/SKILL.md": "---\nname: routing\ndescription: routing\n---\nCheck regions\n"} {
		file := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"mission", "context", "--id", "M", "--scope", "project", "--query", "routing", "--format", "auto", "--profiles", root, "--skills", filepath.Join(root, "skills"), "--graph-root", root, "--package", ".", "--model", "gpt-5.6-luna", "--window", "1024", "--reserve", "100", "--used", "50"}
	code, e := runDB(t, db, args...)
	if code != 0 {
		t.Fatal(code, e.Error)
	}
	m := resultMap(t, e)
	if len(m["inputs"].(map[string]any)) != 4 || m["token_limit"] != float64(874) || !strings.Contains(m["text"].(string), "Dispatch") {
		t.Fatal(m)
	}
	if code, _ := runDB(t, db, append(args, "--used", "920")...); code != ExitBlocked {
		t.Fatal(code)
	}
}
