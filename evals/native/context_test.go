package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Y4NN777/7codagents-orch/internal/cli"
)

func TestChainContext(t *testing.T) {
	if os.Getenv("ORCH_VERIFY_ISOLATION") != "1" {
		t.Skip("requires bwrap")
	}
	for _, format := range []string{"json", "toon"} {
		root := t.TempDir()
		app := cli.New(io.Discard, io.Discard)
		app.DBPath = filepath.Join(root, "state.db")
		if _, err := invoke(app, "mission", "create", "--id", "M", "--goal", "fixture", "--criterion", "passes"); err != nil {
			t.Fatal(err)
		}
		c := chain{Format: format}
		text, err := c.context(app, root, "R05")
		if c.Render == nil || c.Render.SourceID != "bundle" || c.Render.SourceRevision != 1 || c.Render.NoteRevision != 1 || !artifactDigest.MatchString(c.Render.NoteDigest) || c.Render.PromptDigest != sum([]byte(text)) {
			t.Fatal("missing render evidence")
		}
		table, renderErr := renderRules(format, rules())
		if renderErr != nil || text != examplePrompt("R05", table) {
			t.Fatal("prompt replay mismatch", err, renderErr)
		}
		if err != nil || !strings.Contains(text, "Apply only row R05") || !strings.Contains(text, "MANGO") || c.Tasks != 3 || c.Skill == "" || c.TableBytes == 0 {
			t.Fatal(c, text, err)
		}
	}
}
