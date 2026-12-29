package main

import (
	"io"
	"path/filepath"
	"testing"

	"github.com/Y4NN777/7codagents-orch/internal/cli"
)

func TestLongPrompt(t *testing.T) {
	root := t.TempDir()
	app := cli.New(io.Discard, io.Discard)
	app.DBPath = filepath.Join(root, "state.db")
	if _, err := invoke(app, "mission", "create", "--id", "M", "--goal", "release", "--criterion", "valid"); err != nil {
		t.Fatal(err)
	}
	if _, err := invoke(app, "mission", "transition", "--id", "M", "--to", "Ready"); err != nil {
		t.Fatal(err)
	}
	if err := seedInventory(app.DBPath); err != nil {
		t.Fatal(err)
	}
	canonical := ""
	for _, format := range []string{"markdown", "json", "toon", "auto"} {
		r := longRecord{Requested: format}
		args, err := r.preview(app)
		if err != nil || len(args) == 0 || r.Bytes < 35000 || r.Bytes > 65536 || r.Sources != records || r.Digest == "" {
			t.Fatal(r, err)
		}
		if canonical == "" {
			canonical = r.Canonical
		}
		if canonical != r.Canonical {
			t.Fatal("changed data")
		}
		if format == "auto" && r.Selected != "toon" {
			t.Fatal(r)
		}
	}
}
