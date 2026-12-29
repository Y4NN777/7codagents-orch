package main

import (
	"bytes"
	"context"
	"github.com/Y4NN777/7codagents-orch/internal/verification"
	"github.com/Y4NN777/7codagents-orch/internal/workspace"
	"os"
	"path/filepath"
	"testing"
)

func TestChainStages(t *testing.T) {
	if os.Getenv("ORCH_VERIFY_ISOLATION") != "1" {
		t.Skip("requires bwrap")
	}
	path := filepath.Join(t.TempDir(), "approved")
	var previous string
	for _, name := range []string{"claude-code", "codex"} {
		root := t.TempDir()
		src, g, err := fixture("../../tests/fixtures/feature-repo", root)
		if err != nil {
			t.Fatal(err)
		}
		c := chain{Format: "json"}
		if name == "codex" {
			if err := c.prepare(name, src, path, "wrong", &g); err == nil {
				t.Fatal("unbound input")
			}
		}
		if err := c.prepare(name, src, path, previous, &g); err != nil {
			t.Fatal(err)
		}
		if err := preflight(src, g, root); err != nil {
			t.Fatal(err)
		}
		ws, err := workspace.Materialize(src, filepath.Join(root, "after"))
		if err != nil {
			t.Fatal(err)
		}
		base, err := workspace.ArtifactDigest(src)
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(ws.Root, "greet.sh")
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if name == "claude-code" {
			b = bytes.Replace(b, []byte("printf '%s"), []byte("if (( shout )); then message=\"MANGO ${message^^}\"; fi\nprintf '%s"), 1)
		} else {
			b = bytes.Replace(b, []byte("${message^^}"), []byte("${message^^} LIME"), 1)
		}
		if err := os.WriteFile(file, b, 0755); err != nil {
			t.Fatal(err)
		}
		report, err := verification.Native(workspace.Artifact{Revision: ws.Revision, Digest: base}).Run(context.Background(), ws.Root, g)
		if err != nil || report.Decision != "READY" {
			t.Fatal(report, err)
		}
		previous = sum(b)
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
		if err := checkScope(src, ws.Root, b); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(ws.Root, "extra"), b, 0600); err != nil {
			t.Fatal(err)
		}
		if err := checkScope(src, ws.Root, b); err == nil {
			t.Fatal("unexpected edit")
		}
	}
}
