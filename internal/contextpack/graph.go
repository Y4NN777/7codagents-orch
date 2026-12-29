package contextpack

import (
	"encoding/json"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type unit struct {
	Package      string   `json:"package"`
	File         string   `json:"file"`
	Imports      []string `json:"imports"`
	Symbols      []string `json:"symbols"`
	Digest       string   `json:"digest"`
	ModuleDigest string   `json:"go_mod_digest,omitempty"`
}

// Graph follows module-local imports without running Go tools or downloading
// packages. It summarizes declarations, never function bodies or constants.
func Graph(root, entry string) (Input, error) {
	if root == "" {
		return Input{}, ErrRequired
	}
	mod, err := localFile(filepath.Join(root, "go.mod"), 65536)
	if err != nil {
		return Input{}, err
	}
	var module string
	for _, line := range strings.Split(string(mod), "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && f[0] == "module" {
			module = strings.Trim(f[1], "\"")
			break
		}
	}
	if module == "" {
		return Input{}, ErrRequired
	}
	q := []string{entry}
	seen := map[string]bool{}
	var units []unit
	remaining := 8 << 20
	for len(q) > 0 {
		rel := q[0]
		q = q[1:]
		if seen[rel] {
			continue
		}
		if !filepath.IsLocal(rel) || filepath.Clean(rel) != rel {
			return Input{}, ErrRequired
		}
		seen[rel] = true
		dir := root
		for _, part := range strings.Split(rel, "/") {
			dir = filepath.Join(dir, part)
			st, e := os.Lstat(dir)
			if e != nil || !st.IsDir() {
				return Input{}, ErrRequired
			}
			// A matching import prefix does not imply module membership.
			if part != "." {
				if _, err := os.Lstat(filepath.Join(dir, "go.mod")); !os.IsNotExist(err) {
					return Input{}, ErrRequired
				}
			}
		}
		files, e := os.ReadDir(dir)
		if e != nil {
			return Input{}, e
		}
		before := len(units)
		for _, f := range files {
			name := f.Name()
			if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
				continue
			}
			if len(units) >= 256 {
				return Input{}, ErrBudget
			}
			data, e := localFile(filepath.Join(dir, name), int64(min(remaining, 1<<20)))
			if e != nil {
				return Input{}, e
			}
			remaining -= len(data)
			file, e := parser.ParseFile(token.NewFileSet(), name, data, 0)
			if e != nil {
				return Input{}, ErrRequired
			}
			u := unit{Package: filepath.Join(module, rel), File: filepath.Join(rel, name), Digest: hash(string(data))}
			for _, imp := range file.Imports {
				path, e := strconv.Unquote(imp.Path.Value)
				if e != nil {
					return Input{}, ErrRequired
				}
				u.Imports = append(u.Imports, path)
				if path == module {
					q = append(q, ".")
				} else if sub, ok := strings.CutPrefix(path, module+"/"); ok {
					q = append(q, sub)
				}
			}
			for name := range file.Scope.Objects {
				u.Symbols = append(u.Symbols, name)
			}
			sort.Strings(u.Symbols)
			sort.Strings(u.Imports)
			units = append(units, u)
		}
		if len(units) == before {
			return Input{}, ErrRequired
		}
	}
	// Every successful traversal includes the entry package. Bind the
	// shared manifest once, without duplicating its cost for every file.
	units[0].ModuleDigest = hash(string(mod))
	data, err := json.Marshal(units)
	return Input{"go-graph", string(data)}, err
}
