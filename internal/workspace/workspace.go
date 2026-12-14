// Package workspace prepares owned disposable repositories from trusted input
// snapshots. It separates source trees; it does not sandbox worker processes.
package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
)

var (
	ErrUnsupported = errors.New("workspace: mandatory isolation unsupported")
	ErrExists      = errors.New("workspace: reservation already exists")
)

type Spec struct {
	Root             string
	Source           string
	MissionID        string
	AssignmentID     string
	RequireIsolation bool
}

type Manifest struct {
	SchemaVersion string `json:"schema_version"`
	MissionID     string `json:"mission_id"`
	AssignmentID  string `json:"assignment_id"`
	Path          string `json:"path"`
	InputDigest   string `json:"input_digest"`
	BaseRevision  string `json:"base_revision"`
	Isolation     string `json:"isolation"`
}

func Prepare(ctx context.Context, spec Spec) (Manifest, error) {
	if err := ctx.Err(); err != nil {
		return Manifest{}, err
	}
	if spec.RequireIsolation {
		return Manifest{}, ErrUnsupported
	}
	if !mission.ValidID(spec.MissionID) || !mission.ValidID(spec.AssignmentID) {
		return Manifest{}, errors.New("workspace: invalid mission or assignment ID")
	}
	if spec.Root == "" || spec.Source == "" {
		return Manifest{}, errors.New("workspace: root and source required")
	}
	root, err := filepath.Abs(spec.Root)
	if err != nil {
		return Manifest{}, err
	}
	source, err := filepath.Abs(spec.Source)
	if err != nil {
		return Manifest{}, err
	}
	if within(root, source) || within(source, root) {
		return Manifest{}, errors.New("workspace: source and root must not overlap")
	}
	if err := directory(source, false); err != nil {
		return Manifest{}, err
	}
	if err := directory(root, true); err != nil {
		return Manifest{}, err
	}
	parent := filepath.Join(root, spec.MissionID)
	if err := directory(parent, true); err != nil {
		return Manifest{}, err
	}
	owner := filepath.Join(parent, spec.AssignmentID)
	if err := os.Mkdir(owner, 0o700); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return Manifest{}, ErrExists
		}
		return Manifest{}, err
	}
	complete := false
	defer func() {
		if !complete {
			_ = os.RemoveAll(owner)
		}
	}()
	repo := filepath.Join(owner, "repo")
	if err := os.Mkdir(repo, 0o700); err != nil {
		return Manifest{}, err
	}
	digest, err := copySnapshot(ctx, source, repo)
	if err != nil {
		return Manifest{}, err
	}
	git := func(args ...string) (string, error) {
		argv := append([]string{"-c", "core.hooksPath=/dev/null", "-c", "commit.gpgSign=false", "-c", "user.name=7codagents fixture", "-c", "user.email=fixture@7codagents.invalid", "-C", repo}, args...)
		cmd := exec.CommandContext(ctx, "git", argv...)
		cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + owner, "LANG=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_ATTR_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0"}
		out, err := cmd.CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("workspace git %s: %w: %s", args[0], err, out)
		}
		return strings.TrimSpace(string(out)), nil
	}
	if _, err := git("init", "-q", "--initial-branch=mission", "--template="); err != nil {
		return Manifest{}, err
	}
	if _, err := git("add", "--force", "--all", "--", "."); err != nil {
		return Manifest{}, err
	}
	if _, err := git("commit", "-q", "--allow-empty", "--no-gpg-sign", "-m", "chore: initialize disposable fixture"); err != nil {
		return Manifest{}, err
	}
	revision, err := git("rev-parse", "HEAD")
	if err != nil {
		return Manifest{}, err
	}
	m := Manifest{SchemaVersion: "1", MissionID: spec.MissionID, AssignmentID: spec.AssignmentID, Path: repo, InputDigest: digest, BaseRevision: revision, Isolation: "advisory"}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return Manifest{}, err
	}
	file, err := os.OpenFile(filepath.Join(owner, "manifest.json"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return Manifest{}, err
	}
	_, writeErr := file.Write(append(data, '\n'))
	syncErr := file.Sync()
	closeErr := file.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		return Manifest{}, err
	}
	dir, err := os.Open(owner)
	if err != nil {
		return Manifest{}, err
	}
	syncErr = dir.Sync()
	closeErr = dir.Close()
	if err := errors.Join(syncErr, closeErr); err != nil {
		return Manifest{}, err
	}
	complete = true
	return m, nil
}

func within(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

// directory rejects symlink ancestors. Its caller owns the trusted state
// directories; this is input validation, not an adversarial filesystem sandbox.
func directory(path string, create bool) error {
	if path != filepath.Dir(path) {
		if err := directory(filepath.Dir(path), create); err != nil {
			return err
		}
	}
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) && create {
		if err := os.Mkdir(path, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
		info, err = os.Lstat(path)
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("workspace: not a real directory: %s", path)
	}
	return nil
}

func copySnapshot(ctx context.Context, source, repo string) (string, error) {
	hash := sha256.New()
	var total int64
	files := 0
	entries := 0
	err := filepath.WalkDir(source, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if path == source {
			return nil
		}
		entries++
		if entries > 1024 {
			return errors.New("workspace: snapshot exceeds 1024 entries")
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		if entry.Name() == ".git" {
			return errors.New("workspace: source must be an exported snapshot without .git metadata")
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		dest := filepath.Join(repo, rel)
		if info.IsDir() {
			name := filepath.ToSlash(rel)
			fmt.Fprintf(hash, "D%d:%s\n", len(name), name)
			return os.Mkdir(dest, 0o755)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("workspace: unsupported snapshot entry: %s", rel)
		}
		files++
		total += info.Size()
		if files > 512 || total > 16<<20 {
			return errors.New("workspace: snapshot exceeds 512 files or 16 MiB")
		}
		mode := fs.FileMode(0o644) | info.Mode()&0o111
		fmt.Fprintf(hash, "%d:%s:%03o:%d\n", len(filepath.ToSlash(rel)), filepath.ToSlash(rel), mode, info.Size())
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if err != nil {
			return err
		}
		n, copyErr := io.Copy(io.MultiWriter(out, hash), io.LimitReader(in, info.Size()+1))
		syncErr := out.Sync()
		closeErr := out.Close()
		if err := errors.Join(copyErr, syncErr, closeErr); err != nil {
			return err
		}
		if n != info.Size() {
			return fmt.Errorf("workspace: input changed while copying: %s", rel)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}
