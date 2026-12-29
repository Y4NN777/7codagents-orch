package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestKnowledgeGraph(t *testing.T) {
	db := dbPath(t)
	readyCLI(t, db, "M")
	file := filepath.Join(t.TempDir(), "note")
	if e := os.WriteFile(file, []byte("internal detail"), 0600); e != nil {
		t.Fatal(e)
	}
	if code, e := runDB(t, db, "knowledge", "put", "--mission", "M", "--scope", "private", "--id", "D", "--file", file, "--expect", "0"); code != 0 {
		t.Fatal(e.Error)
	}
	for _, scope := range []string{"project", "private"} {
		code, e := runDB(t, db, "mission", "graph", "--id", "M", "--project", "P", "--scope", scope, "--query", "detail", "--format", "turtle")
		if code != 0 {
			t.Fatal(e.Error)
		}
		text := resultMap(t, e)["turtle"].(string)
		if strings.Contains(text, "internal detail") || strings.Contains(text, "orch:Knowledge") != (scope == "private") {
			t.Fatal(text)
		}
	}
	code, e := runDB(t, db, "mission", "context", "--id", "M", "--knowledge-project", "P", "--scope", "project", "--query", "detail", "--format", "auto")
	if code != 0 || !strings.Contains(resultMap(t, e)["text"].(string), "mishkan-graph") {
		t.Fatal(e.Error)
	}
}
