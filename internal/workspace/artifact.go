package workspace

import (
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

// Artifact binds Git HEAD to the actual working files, including untracked
// files. The digest is authoritative even when HEAD does not change.
type Artifact struct {
	Revision string
	Digest   string
	Dirty    bool
}

var commitID = regexp.MustCompile("^[a-f0-9]{40}([a-f0-9]{24})?$")

func Fingerprint(root string) (Artifact, error) {
	info, err := os.Lstat(filepath.Join(root, ".git"))
	if err != nil || !info.IsDir() {
		return Artifact{}, ErrNotWorkspace
	}
	rev, err := gitOutput(root, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return Artifact{}, err
	}
	rev = strings.TrimSpace(rev)
	if !commitID.MatchString(rev) {
		return Artifact{}, ErrNotWorkspace
	}
	status, err := gitOutput(root, "-c", "core.fsmonitor=false", "status", "--porcelain", "--ignored", "--untracked-files=all", "--", ".", ":(exclude).orch", ":(exclude).orch-workspace")
	if err != nil {
		return Artifact{}, err
	}
	digest, err := ArtifactDigest(root)
	return Artifact{Revision: rev, Digest: digest, Dirty: status != ""}, err
}

func artifactMetadata(rel string) bool { return rel == ".git" || rel == ".orch" || rel == MarkerName }

// ArtifactDigest frames each entry by name length, type, permissions and
// byte count. Reject special files and nested repositories in this slice.
func ArtifactDigest(root string) (string, error) {
	h := sha256.New()
	entries := 0
	remaining := int64(64 << 20)
	err := filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if rel == "." {
			if !e.IsDir() {
				return ErrInvalidSource
			}
			return nil
		}
		if artifactMetadata(rel) {
			if e.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		entries++
		if entries > 10000 || e.Name() == ".git" {
			return ErrInvalidSource
		}
		if e.IsDir() {
			fmt.Fprintf(h, "d%d:%s", len(rel), rel)
			return nil
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return ErrUnsupportedFile
		}
		if info.Size() > remaining {
			return ErrInvalidSource
		}
		remaining -= info.Size()
		fmt.Fprintf(h, "f%d:%s:%o:%d:", len(rel), rel, info.Mode().Perm(), info.Size())
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		n, err := io.Copy(h, io.LimitReader(f, info.Size()+1))
		if err != nil {
			return err
		}
		if n != info.Size() {
			return fmt.Errorf("artifact changed during read")
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("sha256:%x", h.Sum(nil)), nil
}

var baseDigest = regexp.MustCompile("^sha256:[a-f0-9]{64}$")

// NativeFingerprint accepts working files on the controller's original,
// unpacked main branch. Never invoke Git using an agent's configuration.
// The authoritative snapshot excludes .git, just like CopyArtifact.
func NativeFingerprint(root string, base Artifact) (Artifact, error) {
	if !commitID.MatchString(base.Revision) || !baseDigest.MatchString(base.Digest) {
		return Artifact{}, ErrNotWorkspace
	}
	for _, rel := range []string{".", ".git", ".git/refs", ".git/refs/heads"} {
		info, err := os.Lstat(filepath.Join(root, rel))
		if err != nil || !info.IsDir() {
			return Artifact{}, ErrNotWorkspace
		}
	}
	for rel, want := range map[string]string{".git/HEAD": "ref: refs/heads/main\n", ".git/refs/heads/main": base.Revision + "\n"} {
		path := filepath.Join(root, rel)
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() != int64(len(want)) {
			return Artifact{}, ErrNotWorkspace
		}
		f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
		if err != nil {
			return Artifact{}, err
		}
		content, err := io.ReadAll(io.LimitReader(f, int64(len(want)+1)))
		f.Close()
		if err != nil || string(content) != want {
			return Artifact{}, ErrNotWorkspace
		}
	}
	digest, err := ArtifactDigest(root)
	if err != nil {
		return Artifact{}, err
	}
	return Artifact{Revision: base.Revision, Digest: digest, Dirty: digest != base.Digest}, nil
}
