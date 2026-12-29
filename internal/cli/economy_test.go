package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestEconomyCLI(t *testing.T) {
	db := dbPath(t)
	readyCLI(t, db, "M")
	path := filepath.Join(t.TempDir(), "observations")
	line := func(i int) string {
		return fmt.Sprintf(`{"id":"run-%d","model":"gpt-5.6-luna","workload":"routing","basis":"estimated","format":"json","mode":"full","usd":0.01,"verified":true}`+"\n", i)
	}
	if e := os.WriteFile(path, []byte(line(1)+line(2)), 0600); e != nil {
		t.Fatal(e)
	}
	args := []string{"mission", "context", "--id", "M", "--format", "auto", "--query", "routing", "--scope", "project", "--model", "gpt-5.6-luna", "--window", "4096", "--history", path, "--workload", "routing", "--cost-basis", "estimated"}
	code, e := runDB(t, db, args...)
	if code != 0 {
		t.Fatal(e.Error)
	}
	r := resultMap(t, e)
	if r["format"] != "json" || r["economy"] == nil {
		t.Fatal(r)
	}
	if err := os.WriteFile(path, []byte(line(1)+line(1)), 0600); err != nil {
		t.Fatal(err)
	}
	if c, _ := runDB(t, db, args...); c != ExitBlocked {
		t.Fatal(c)
	}
}
