// Package integration combines immutable worker commits in a trusted
// controller repository without touching its worktree, index or branches.
package integration

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Y4NN777/7codagents-orch/internal/execution"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
)

type Change struct {
	Task, Commit string
	Paths        []string
	Format       string `json:"format,omitempty"`
}
type Batch struct {
	Mission  string `json:"mission"`
	Receipt  string `json:"receipt"`
	Artifact string `json:"artifact"`
}

type Plan struct {
	Batch                 *Batch `json:"batch,omitempty"`
	Repo, ID, Base, Check string
	Changes               []Change
}
type Review struct {
	Tree, Token string
	Files       []string
	Edits       []FileReview `json:",omitempty"`
}
type Result struct{ Commit, Tree, Ref string }

var ErrConflict = errors.New("integration refused: invalid ownership, stale revision or conflicting changes")
var oid = regexp.MustCompile("^[a-f0-9]{40}$")

type repo struct {
	ctx context.Context
	dir string
}

func (r repo) git(input string, args ...string) (string, error) {
	cmd := exec.CommandContext(r.ctx, "git", append([]string{"--no-replace-objects", "-c", "core.hooksPath=/dev/null", "-c", "commit.gpgSign=false"}, args...)...)
	cmd.Dir = r.dir
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + os.Getenv("HOME"), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C"}
	cmd.Stdin = strings.NewReader(input)
	cmd.WaitDelay = time.Second
	var out bytes.Buffer
	cmd.Stdout = &limited{&out, 8 << 20}
	if e := cmd.Run(); e != nil {
		return "", fmt.Errorf("git %s: %w", args[0], e)
	}
	return out.String(), nil
}

type limited struct {
	b     *bytes.Buffer
	limit int
}

func (w *limited) Write(p []byte) (int, error) {
	if w.b.Len()+len(p) > w.limit {
		return 0, ErrConflict
	}
	return w.b.Write(p)
}
func (r repo) id(args ...string) (string, error) {
	out, e := r.git("", args...)
	out = strings.TrimSpace(out)
	if e != nil || !oid.MatchString(out) {
		return "", ErrConflict
	}
	return out, nil
}
func validPath(p string) bool {
	return utf8.ValidString(p) && filepath.IsLocal(p) && filepath.Clean(p) == p && p != "." && !strings.ContainsAny(p, "\x00\r\n\t") && !slices.Contains(strings.Split(p, "/"), ".git")
}
func (r repo) files(tree string) (map[string]string, error) {
	raw, e := r.git("", "ls-tree", "-rz", tree)
	if e != nil {
		return nil, e
	}
	files := map[string]string{}
	for _, line := range strings.Split(strings.TrimSuffix(raw, "\x00"), "\x00") {
		if line == "" {
			continue
		}
		meta, path, ok := strings.Cut(line, "\t")
		if !ok || !validPath(path) || len(files) >= 4096 || !(strings.HasPrefix(meta, "100644 blob ") || strings.HasPrefix(meta, "100755 blob ")) {
			return nil, ErrConflict
		}
		files[path] = meta
	}
	return files, nil
}
func ref(id string) string { return "refs/orch/integrations/" + id }

// Preview merges disjoint file changes only. Every actual path must be
// named by exactly one task. The check is pinned to the base tree.
func Preview(ctx context.Context, p Plan) (Review, error) {
	var v Review
	if !mission.ValidID(p.ID) || !filepath.IsAbs(p.Repo) || !oid.MatchString(p.Base) || !validPath(p.Check) || len(p.Changes) < 2 || len(p.Changes) > 32 {
		return v, ErrConflict
	}
	r := repo{ctx, p.Repo}
	if _, e := r.git("", "check-ref-format", ref(p.ID)); e != nil {
		return v, ErrConflict
	}
	if typ, e := r.git("", "cat-file", "-t", p.Base); e != nil || typ != "commit\n" {
		return v, ErrConflict
	}
	base, e := r.files(p.Base)
	if e != nil || base[p.Check] == "" {
		return v, ErrConflict
	}
	owners := map[string]string{}
	tasks := map[string]bool{}
	expected := maps.Clone(base)
	for _, c := range p.Changes {
		if c.Format != "" && (p.Batch == nil || c.Format != editFormat || len(c.Paths) > maxBatchPaths) {
			return v, ErrConflict
		}
		if !mission.ValidID(c.Task) || tasks[c.Task] || !oid.MatchString(c.Commit) || len(c.Paths) == 0 || len(c.Paths) > 4096 {
			return v, ErrConflict
		}
		tasks[c.Task] = true
		if typ, e := r.git("", "cat-file", "-t", c.Commit); e != nil || typ != "commit\n" {
			return v, ErrConflict
		}
		if b, e := r.id("merge-base", p.Base, c.Commit); e != nil || b != p.Base {
			return v, ErrConflict
		}
		for _, path := range c.Paths {
			if !validPath(path) || path == p.Check || owners[path] != "" {
				return v, ErrConflict
			}
			owners[path] = c.Task
		}
		raw, e := r.git("", "diff-tree", "--no-ext-diff", "--no-renames", "-r", "--name-only", "-z", p.Base, c.Commit)
		if e != nil || raw == "" {
			return v, ErrConflict
		}
		for _, path := range strings.Split(strings.TrimSuffix(raw, "\x00"), "\x00") {
			if owners[path] != c.Task {
				return v, ErrConflict
			}
			v.Files = append(v.Files, path)
		}

	}
	for path := range owners {
		for dir := filepath.Dir(path); dir != "."; dir = filepath.Dir(dir) {
			if owners[dir] != "" && owners[dir] != owners[path] {
				return v, ErrConflict
			}
		}
	}
	// Use a private index. Populate it from pinned blobs, avoiding filters,
	// merge drivers and changes to the operator's working files.
	tmp, e := os.MkdirTemp("", "orch-index-")
	if e != nil {
		return v, e
	}
	defer os.RemoveAll(tmp)
	index := filepath.Join(tmp, "index")
	ir := repo{ctx, p.Repo}
	if _, e = ir.index(index, "", "read-tree", p.Base); e != nil {
		return v, e
	}
	var edits strings.Builder
	for _, c := range p.Changes {
		files, e := r.files(c.Commit)
		if e != nil {
			return v, e
		}
		if c.Format == editFormat {
			for _, path := range c.Paths {
				item, err := reviewEdit(c.Task, path, base, files)
				if err != nil {
					return v, err
				}
				v.Edits = append(v.Edits, item)
			}
		}
		for _, path := range v.Files {
			if owners[path] != c.Task {
				continue
			}
			meta := files[path]
			if meta != "" {
				expected[path] = meta
			} else {
				delete(expected, path)
			}
			if meta == "" {
				meta = "0 " + strings.Repeat("0", 40)
			}
			fmt.Fprintf(&edits, "%s\t%s%c", meta, path, 0)
		}
	}
	if _, e = ir.index(index, edits.String(), "update-index", "-z", "--index-info"); e != nil {
		return v, e
	}
	raw, e := ir.index(index, "", "write-tree")
	v.Tree = strings.TrimSpace(raw)
	if e != nil || !oid.MatchString(v.Tree) {
		return v, ErrConflict
	}
	actual, e := r.files(v.Tree)
	if e != nil {
		return v, e
	}
	if !maps.Equal(actual, expected) || actual[p.Check] != base[p.Check] {
		return v, ErrConflict
	}
	slices.Sort(v.Files)
	data, e := json.Marshal([]any{p, v.Tree, v.Files})
	if e != nil {
		return v, e
	}
	v.Token = fmt.Sprintf("sha256:%x", sha256.Sum256(data))
	return v, nil
}
func (r repo) index(path, input string, args ...string) (string, error) {
	cmd := exec.CommandContext(r.ctx, "git", append([]string{"-c", "core.hooksPath=/dev/null", "--no-replace-objects"}, args...)...)
	cmd.Dir = r.dir
	cmd.Env = []string{"PATH=/usr/bin:/bin", "GIT_INDEX_FILE=" + path, "HOME=/nonexistent", "GIT_CONFIG_NOSYSTEM=1"}
	cmd.Stdin = strings.NewReader(input)
	out, e := cmd.Output()
	return string(out), e
}

func (r repo) verify(tree, check string) error {
	files, e := r.files(tree)
	if e != nil {
		return e
	}
	dir, e := os.MkdirTemp("", "orch-check-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(dir)
	total := 0
	for path, meta := range files {
		data, e := r.git("", "cat-file", "blob", strings.Fields(meta)[2])
		total += len(data)
		if e != nil || total > 64<<20 {
			return ErrConflict
		}
		dest := filepath.Join(dir, path)
		if e = os.MkdirAll(filepath.Dir(dest), 0700); e != nil {
			return e
		}
		mode := os.FileMode(0600)
		if strings.HasPrefix(meta, "100755") {
			mode = 0700
		}
		if e = os.WriteFile(dest, []byte(data), mode); e != nil {
			return e
		}
	}
	argv := execution.IsolatedBash("/usr/bin/bwrap", dir, check)
	cmd := exec.CommandContext(r.ctx, argv[0], argv[1:]...)
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	cmd.WaitDelay = time.Second
	if e = cmd.Run(); e != nil {
		return fmt.Errorf("isolated integration check: %w", e)
	}
	return nil
}

func Apply(ctx context.Context, p Plan, approval string) (Result, error) {
	if p.Batch != nil {
		return Result{}, ErrConflict
	}
	return apply(ctx, p, approval, nil)
}

// ApplyBatch rechecks the approved evidence after isolated acceptance,
// immediately before publishing the immutable candidate.
func ApplyBatch(ctx context.Context, p Plan, approval string, check func() error) (Result, error) {
	if p.Batch == nil || check == nil {
		return Result{}, ErrConflict
	}
	return apply(ctx, p, approval, check)
}

func apply(ctx context.Context, p Plan, approval string, check func() error) (Result, error) {
	if _, ok := ctx.Deadline(); !ok {
		return Result{}, ErrConflict
	}
	v, e := Preview(ctx, p)
	if e != nil || v.Token != approval {
		return Result{}, ErrConflict
	}
	r := repo{ctx, p.Repo}
	if tip, err := r.readTip(ref(p.ID)); err != nil || tip != "" {
		return Result{}, ErrConflict
	}
	if e = r.verify(v.Tree, p.Check); e != nil {
		return Result{}, e
	}
	args := []string{"commit-tree", v.Tree, "-p", p.Base}
	for _, c := range p.Changes {
		args = append(args, "-p", c.Commit)
	}
	args = append(args, "-m", integrationMessage(p.ID, v.Token))
	commit, e := r.id(args...)
	if e != nil {
		return Result{}, e
	}
	name := ref(p.ID)
	if check != nil {
		if e := check(); e != nil {
			return Result{}, e
		}
	}
	if _, e = r.git("", "update-ref", "--no-deref", "--create-reflog", name, commit, strings.Repeat("0", 40)); e != nil {
		return Result{}, ErrConflict
	}
	return Result{commit, v.Tree, name}, nil
}

// Rollback restores only the exact first parent tree, retaining the
// integration and its worker commits in the ancestry.
func Rollback(ctx context.Context, p Plan, current string) (string, error) {
	if _, ok := ctx.Deadline(); !ok || !oid.MatchString(current) {
		return "", ErrConflict
	}
	v, e := Preview(ctx, p)
	if e != nil {
		return "", e
	}
	r := repo{ctx, p.Repo}
	if tip, err := r.readTip(ref(p.ID)); err != nil || tip != current {
		return "", ErrConflict
	}
	// A broken acceptance check must not prevent restoring the reviewed base.
	if e = r.matchIntegration(p, v, current); e != nil {
		return "", e
	}
	tree, e := r.id("rev-parse", p.Base+"^{tree}")
	if e != nil {
		return "", e
	}
	restored, e := r.id("commit-tree", tree, "-p", current, "-m", rollbackMessage(p))
	if e != nil {
		return "", e
	}
	if _, e = r.git("", "update-ref", "--no-deref", ref(p.ID), restored, current); e != nil {
		return "", ErrConflict
	}
	return restored, nil
}

func (r repo) matchIntegration(p Plan, v Review, expected string) error {
	parents := []string{p.Base}
	for _, c := range p.Changes {
		parents = append(parents, c.Commit)
	}
	metadata, e := r.git("", "show", "-s", "--format=%T%n%P%n%B", expected)
	want := v.Tree + "\n" + strings.Join(parents, " ") + "\n" + integrationMessage(p.ID, v.Token)
	if e != nil || strings.TrimRight(metadata, "\n") != want {
		return ErrConflict
	}
	return nil
}

// Receipt attests to the combined tree at the time of the isolated check.
// Verify again at consumption because a rollback can advance the reference.
type Receipt struct {
	Result
	Plan string
}

func Verify(ctx context.Context, p Plan, expected string) (Receipt, error) {
	if p.Batch != nil {
		return Receipt{}, ErrConflict
	}
	return verify(ctx, p, expected, nil)
}

// VerifyBatch refreshes evidence after isolated acceptance and before
// observing the final Git tip. A rollback during either step invalidates
// the receipt even if the approved batch workspace is unchanged.
func VerifyBatch(ctx context.Context, p Plan, expected string, check func() error) (Receipt, error) {
	if p.Batch == nil || check == nil {
		return Receipt{}, ErrConflict
	}
	return verify(ctx, p, expected, check)
}

func verify(ctx context.Context, p Plan, expected string, check func() error) (Receipt, error) {
	if _, ok := ctx.Deadline(); !ok || !oid.MatchString(expected) {
		return Receipt{}, ErrConflict
	}
	v, e := Preview(ctx, p)
	if e != nil {
		return Receipt{}, e
	}
	r := repo{ctx, p.Repo}
	name := ref(p.ID)
	current := func() bool {
		tip, e := r.readTip(name)
		return e == nil && tip == expected
	}
	if !current() {
		return Receipt{}, ErrConflict
	}
	if e = r.matchIntegration(p, v, expected); e != nil {
		return Receipt{}, e
	}
	if e = r.verify(v.Tree, p.Check); e != nil {
		return Receipt{}, e
	}
	if check != nil {
		if err := check(); err != nil {
			return Receipt{}, err
		}
	}
	if !current() {
		return Receipt{}, ErrConflict
	}
	return Receipt{Result{expected, v.Tree, name}, v.Token}, nil
}

func integrationMessage(id, token string) string {
	return "Integrate " + id + "\n\nApproved plan " + token
}

// Observation is a snapshot of publication, never an acceptance receipt.
type Observation struct {
	State       string `json:"state"`
	Ref         string `json:"ref"`
	Tip         string `json:"tip"`
	Integration string `json:"integration"`
	Plan        string `json:"plan"`
}

func (r repo) readTip(name string) (string, error) {
	raw, err := r.git("", "for-each-ref", "--format=%(refname)%00%(objectname)%00%(symref)", name)
	if err != nil {
		return "", err
	}
	if raw == "" {
		// for-each-ref omits dangling symbolic references.
		_, err := r.git("", "symbolic-ref", "-q", name)
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 {
			return "", ErrConflict
		}
		return "", nil
	}
	parts := strings.Split(strings.TrimSuffix(raw, "\n"), "\x00")
	if len(parts) != 3 || parts[0] != name || !oid.MatchString(parts[1]) || parts[2] != "" {
		return "", ErrConflict
	}
	return parts[1], nil
}

// Status reconciles a lost CLI response using the durable integration ref.
// It neither replays acceptance nor advances a ref.
func Status(ctx context.Context, p Plan) (Observation, error) {
	if _, ok := ctx.Deadline(); !ok {
		return Observation{}, ErrConflict
	}
	v, err := Preview(ctx, p)
	if err != nil {
		return Observation{}, err
	}
	r := repo{ctx, p.Repo}
	name := ref(p.ID)
	tip, err := r.readTip(name)
	if err != nil {
		return Observation{}, err
	}
	out := Observation{State: "unpublished", Ref: name, Plan: v.Token, Tip: tip}
	if tip == "" {
		return out, nil
	}
	if r.matchIntegration(p, v, tip) == nil {
		out.State = "applied"
		out.Integration = tip
	} else {
		parent, err := r.id("rev-parse", tip+"^1")
		if err != nil || r.matchIntegration(p, v, parent) != nil {
			return Observation{}, ErrConflict
		}
		tree, err := r.id("rev-parse", p.Base+"^{tree}")
		if err != nil {
			return Observation{}, err
		}
		metadata, err := r.git("", "show", "-s", "--format=%T%n%P%n%B", tip)
		if err != nil || strings.TrimRight(metadata, "\n") != tree+"\n"+parent+"\n"+rollbackMessage(p) {
			return Observation{}, ErrConflict
		}
		out.State = "rolled_back"
		out.Integration = parent
	}
	if latest, err := r.readTip(name); err != nil || latest != tip {
		return Observation{}, ErrConflict
	}
	return out, nil
}

func rollbackMessage(p Plan) string { return "Rollback " + p.ID + " to " + p.Base }

// MatchOutputs binds each verified batch output to all the
// Git entries it owns. Preview separately checks the full diff.
func MatchOutputs(ctx context.Context, p Plan, outputs map[string]string) error {
	if !filepath.IsAbs(p.Repo) || len(outputs) != len(p.Changes) || len(outputs) < 2 || len(outputs) > 32 {
		return ErrConflict
	}
	r := repo{ctx, p.Repo}
	seen := map[string]bool{}
	if !oid.MatchString(p.Base) {
		return ErrConflict
	}
	base, err := r.files(p.Base)
	if err != nil {
		return err
	}
	for _, change := range p.Changes {
		if seen[change.Task] || outputs[change.Task] == "" || !oid.MatchString(change.Commit) || len(change.Paths) == 0 || len(change.Paths) > maxBatchPaths {
			return ErrConflict
		}
		seen[change.Task] = true
		files, err := r.files(change.Commit)
		if err != nil {
			return err
		}
		if change.Format != "" {
			if p.Batch == nil || change.Format != editFormat {
				return ErrConflict
			}
			data, err := r.editOutput(change, base, files)
			if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != outputs[change.Task] {
				return ErrConflict
			}
			continue
		}
		var parts []batchFile
		size := 0
		for _, path := range change.Paths {
			blob, ok := strings.CutPrefix(files[path], "100644 blob ")
			if !validPath(path) || !ok || !oid.MatchString(blob) || strings.HasPrefix(base[path], "100755 ") {
				return ErrConflict
			}
			raw, err := r.git("", "cat-file", "blob", blob)
			size += len(raw)
			if err != nil || size > maxBatchOutput {
				return ErrConflict
			}
			parts = append(parts, batchFile{path, []byte(raw)})
		}
		data, err := encodeOutput(parts)
		if err != nil || len(data) > maxBatchOutput || fmt.Sprintf("%x", sha256.Sum256(data)) != outputs[change.Task] {
			return ErrConflict
		}
	}
	return nil
}
