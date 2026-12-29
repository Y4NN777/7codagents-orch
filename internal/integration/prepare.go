package integration

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
)

// Prepare materializes already authenticated batch outputs as sibling
// commits. Only ApplyBatch may advance the dedicated integration reference.
func Prepare(ctx context.Context, p Plan, outputs map[string][]byte) (Plan, error) {
	if _, ok := ctx.Deadline(); !ok || p.Batch == nil || !mission.ValidID(p.ID) || !filepath.IsAbs(p.Repo) || !oid.MatchString(p.Base) || !validPath(p.Check) || len(outputs) != len(p.Changes) || len(outputs) < 2 || len(outputs) > 32 {
		return Plan{}, ErrConflict
	}
	r := repo{ctx, p.Repo}
	base, err := r.files(p.Base)
	if err != nil || base[p.Check] == "" {
		return Plan{}, ErrConflict
	}
	tasks, paths := map[string]bool{}, map[string]bool{}
	bundles := map[string][]editFile{}
	for _, c := range p.Changes {
		data, ok := outputs[c.Task]
		if !ok || !mission.ValidID(c.Task) || tasks[c.Task] || c.Commit != "" {
			return Plan{}, ErrConflict
		}
		files, err := taskEdits(c, data, base)
		if err != nil {
			return Plan{}, err
		}
		for _, file := range files {
			path := file.Path
			if !validPath(path) || path == p.Check || paths[path] {
				return Plan{}, ErrConflict
			}
			paths[path] = true
		}
		tasks[c.Task] = true
		bundles[c.Task] = files
	}
	for name := range base {
		for parent := filepath.Dir(name); parent != "."; parent = filepath.Dir(parent) {
			if paths[parent] {
				return Plan{}, ErrConflict
			}
		}
	}
	for path := range paths {
		for dir := filepath.Dir(path); dir != "."; dir = filepath.Dir(dir) {
			if paths[dir] || base[dir] != "" {
				return Plan{}, ErrConflict
			}
		}
	}
	tmp, err := os.MkdirTemp("", "orch-prepare-")
	if err != nil {
		return Plan{}, err
	}
	defer os.RemoveAll(tmp)
	p.Changes = slices.Clone(p.Changes)
	errs := make([]error, len(p.Changes))
	var wg sync.WaitGroup
	slots := make(chan struct{}, 4)
	for i := range p.Changes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			c := &p.Changes[i]
			index := filepath.Join(tmp, fmt.Sprint(i))
			c.Commit, errs[i] = r.prepareOne(index, p.Base, c.Task, bundles[c.Task])
		}(i)
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return Plan{}, err
		}
	}
	if _, err := Preview(ctx, p); err != nil {
		return Plan{}, err
	}
	return p, nil
}

func (r repo) prepareOne(index, base, task string, files []editFile) (string, error) {
	var edits strings.Builder
	for _, file := range files {
		if file.Mode == "delete" {
			fmt.Fprintf(&edits, "0 %s\t%s\x00", strings.Repeat("0", 40), file.Path)
			continue
		}
		raw, err := r.git(string(file.Data), "hash-object", "-w", "--stdin")
		blob := strings.TrimSpace(raw)
		if err != nil || !oid.MatchString(blob) {
			return "", ErrConflict
		}
		fmt.Fprintf(&edits, "%s %s\t%s\x00", file.Mode, blob, file.Path)
	}
	if _, err := r.index(index, "", "read-tree", base); err != nil {
		return "", err
	}
	if _, err := r.index(index, edits.String(), "update-index", "-z", "--index-info"); err != nil {
		return "", err
	}
	raw, err := r.index(index, "", "write-tree")
	tree := strings.TrimSpace(raw)
	if err != nil || !oid.MatchString(tree) {
		return "", ErrConflict
	}
	return r.id("commit-tree", tree, "-p", base, "-m", "Prepare batch output for "+task)
}
