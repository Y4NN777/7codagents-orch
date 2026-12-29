package main

import (
	"github.com/Y4NN777/7codagents-orch/internal/cli"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestScheduledHandoff(t *testing.T) {
	if os.Getenv("ORCH_VERIFY_ISOLATION") != "1" {
		t.Skip("requires bwrap")
	}
	root := t.TempDir()
	app := cli.New(io.Discard, io.Discard)
	app.DBPath = filepath.Join(root, "db")
	code := []byte("echo hello\n")
	if err := schedule(app, root, "../../providers/reference.sh", code, sum([]byte("wrong"))); err == nil {
		t.Fatal("incorrect digest")
	}
	app.DBPath = filepath.Join(root, "other")
	if err := schedule(app, root, "../../providers/reference.sh", code, sum(code)); err != nil {
		t.Fatal(err)
	}
	if err := schedule(app, root, "../../providers/reference.sh", code, sum(code)); err == nil {
		t.Fatal("replay")
	}
}
