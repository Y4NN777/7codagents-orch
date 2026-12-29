package workspace

import (
	"os"
	"path/filepath"
	"testing"
)

func TestArtifactFingerprint(t *testing.T) {
	src := t.TempDir()
	ws, err := Materialize(src, filepath.Join(t.TempDir(), "ws"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(ws.Root, ".orch"), 0700); err != nil {
		t.Fatal(err)
	}
	read := func() Artifact {
		t.Helper()
		a, err := Fingerprint(ws.Root)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	original := read()
	if original.Revision != ws.Revision {
		t.Fatal(original)
	}
	write := func(file string) {
		if err := os.WriteFile(filepath.Join(ws.Root, file), []byte("hello"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(".orch/log")
	if read() != original {
		t.Fatal("log changed digest")
	}
	write("new")
	changed := read()
	if changed == original {
		t.Fatal("untracked file ignored")
	}
	dst := filepath.Join(t.TempDir(), "copy")
	if err := CopyArtifact(ws.Root, dst); err != nil {
		t.Fatal(err)
	}
	if digest, err := ArtifactDigest(dst); err != nil || digest != changed.Digest {
		t.Fatal(digest, err)
	}
	if err := os.Chmod(filepath.Join(ws.Root, "new"), 0700); err != nil {
		t.Fatal(err)
	}
	if changed == read() {
		t.Fatal("mode ignored")
	}
	if err := os.Symlink("new", filepath.Join(ws.Root, "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := Fingerprint(ws.Root); err == nil {
		t.Fatal("accepted symlink")
	}
}

func TestNativeFingerprint(t *testing.T) {
	ws, err := Materialize(t.TempDir(), filepath.Join(t.TempDir(), "ws"))
	if err != nil {
		t.Fatal(err)
	}
	base, err := Fingerprint(ws.Root)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir()) // No Git binary or commands in a worker-owned tree.
	if got, err := NativeFingerprint(ws.Root, base); err != nil || got != base {
		t.Fatal(got, err)
	}
	if err := os.WriteFile(filepath.Join(ws.Root, "new"), []byte("output"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := NativeFingerprint(ws.Root, base); err != nil || !got.Dirty || got.Revision != ws.Revision {
		t.Fatal(got, err)
	}
	if _, err := NativeFingerprint(ws.Root, Artifact{}); err == nil {
		t.Fatal("missing input accepted")
	}
	ref := filepath.Join(ws.Root, ".git", "refs", "heads", "main")
	if err := os.WriteFile(ref, []byte("different"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := NativeFingerprint(ws.Root, base); err == nil {
		t.Fatal("changed base accepted")
	}
	if err := os.Remove(ref); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "ref")
	if err := os.WriteFile(target, []byte(ws.Revision+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, ref); err != nil {
		t.Fatal(err)
	}
	if _, err := NativeFingerprint(ws.Root, base); err == nil {
		t.Fatal("linked ref accepted")
	}
}
