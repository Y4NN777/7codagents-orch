package main

import (
	"context"
	"github.com/Y4NN777/7codagents-orch/internal/verification"
	"github.com/Y4NN777/7codagents-orch/internal/workspace"
	"os"
	"path/filepath"
	"testing"
)

func TestLongFixture(t *testing.T) {
	if os.Getenv("ORCH_VERIFY_ISOLATION") != "1" {
		t.Skip("requires bwrap")
	}
	var parent []string
	for step := 0; step < 3; step++ {
		root := t.TempDir()
		f, err := longFixture(root, step, parent)
		if err != nil {
			t.Fatal(err)
		}
		if err := preflight(f.src, f.goal, root); err != nil {
			t.Fatal(err)
		}
		ws, err := workspace.Materialize(f.src, filepath.Join(root, "after"))
		if err != nil {
			t.Fatal(err)
		}
		base, err := workspace.ArtifactDigest(f.src)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(ws.Root, f.file), []byte(f.want), 0644); err != nil {
			t.Fatal(err)
		}
		report, err := verification.Native(workspace.Artifact{Revision: ws.Revision, Digest: base}).Run(context.Background(), ws.Root, f.goal)
		if err != nil || report.Decision != "READY" {
			t.Fatal(report, err)
		}
		parent = append(parent, f.want)
	}
	parent[0] = "drift"
	if _, err := longFixture(t.TempDir(), 2, parent[:2]); err == nil {
		t.Fatal("tampered handoff")
	}
}
