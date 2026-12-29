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
	for _, c := range p.Changes {
		data, ok := outputs[c.Task]
		if !ok || !mission.ValidID(c.Task) || tasks[c.Task] || len(data) > 1<<20 || len(c.Paths) != 1 || c.Commit != "" {
			return Plan{}, ErrConflict
		}
		path := c.Paths[0]
		if !validPath(path) || path == p.Check || paths[path] || strings.HasPrefix(base[path], "100755 ") {
			return Plan{}, ErrConflict
		}
		tasks[c.Task], paths[path] = true, true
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
			c.Commit, errs[i] = r.prepareOne(index, p.Base, c.Task, c.Paths[0], outputs[c.Task])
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

func (r repo) prepareOne(index, base, task, path string, data []byte) (string, error) {
	raw, err := r.git(string(data), "hash-object", "-w", "--stdin")
	blob := strings.TrimSpace(raw)
	if err != nil || !oid.MatchString(blob) {
		return "", ErrConflict
	}
	if _, err = r.index(index, "", "read-tree", base); err != nil {
		return "", err
	}
	if _, err = r.index(index, "100644 "+blob+"\t"+path+"\x00", "update-index", "-z", "--index-info"); err != nil {
		return "", err
	}
	raw, err = r.index(index, "", "write-tree")
	tree := strings.TrimSpace(raw)
	if err != nil || !oid.MatchString(tree) {
		return "", ErrConflict
	}
	return r.id("commit-tree", tree, "-p", base, "-m", "Prepare batch output for "+task)
}
