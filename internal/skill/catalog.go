package skill

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"unicode/utf8"
)

var (
	ErrAmbiguous = errors.New("ambiguous skill name, select a single root")
	ErrMissing   = errors.New("skill not found")
)

type Entry struct {
	Metadata
	Scope string `json:"scope"`
	Path  string `json:"path"`
}

func readHeader(path string) (Metadata, error) {
	root, err := openRoot(path)
	if err != nil {
		return Metadata{}, err
	}
	defer root.Close()
	f, err := openFile(root, "SKILL.md")
	if err != nil {
		return Metadata{}, err
	}
	defer f.Close()
	return header(f, filepath.Base(path))
}

// Search indexes only the frontmatter in direct child directories.
// Never choose between two matching origins on the user's behalf.
func Search(roots []string, query string) ([]Entry, error) {
	return search(roots, query, "")
}

func search(roots []string, query, exact string) ([]Entry, error) {
	result := []Entry{}
	query = strings.ToLower(strings.TrimSpace(query))
	for _, spec := range roots {
		scope, path, _ := strings.Cut(spec, "=")
		switch scope {
		case "bundled", "user", "project", "external", "plugin":
		default:
			return nil, fmt.Errorf("%w: invalid source scope", ErrInvalid)
		}
		if path == "" {
			return nil, ErrInvalid
		}
		abs, err := filepath.Abs(path)
		if err != nil {
			return nil, err
		}
		dir, err := openRoot(abs)
		if err != nil {
			return nil, err
		}
		children, err := dir.ReadDir(4097)
		dir.Close()
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		if len(children) > 4096 {
			return nil, fmt.Errorf("%w: catalogue too large", ErrInvalid)
		}
		for _, child := range children {
			if (exact != "" && child.Name() != exact) || !child.IsDir() || strings.HasPrefix(child.Name(), ".") {
				continue
			}
			packagePath := filepath.Join(abs, child.Name())
			if _, err := os.Lstat(filepath.Join(packagePath, "SKILL.md")); os.IsNotExist(err) {
				continue
			}
			m, err := readHeader(packagePath)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", child.Name(), err)
			}
			fields := []string{m.Name, m.Description, m.Category, strings.Join(m.Tags, " ")}
			if strings.Contains(strings.ToLower(strings.Join(fields, " ")), query) {
				result = append(result, Entry{Metadata: m, Scope: scope, Path: packagePath})
			}
		}
	}
	sort.Slice(result, func(i, j int) bool {
		a, b := result[i], result[j]
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		if a.Scope != b.Scope {
			return a.Scope < b.Scope
		}
		return a.Path < b.Path
	})
	return result, nil
}
func Resolve(roots []string, name string) (Entry, error) {
	if !validName(name) {
		return Entry{}, ErrInvalid
	}
	entries, err := search(roots, "", name)
	if err != nil {
		return Entry{}, err
	}
	var found Entry
	for _, e := range entries {
		if e.Name != name {
			continue
		}
		if found.Name != "" {
			return Entry{}, ErrAmbiguous
		}
		found = e
	}
	if found.Name == "" {
		return Entry{}, ErrMissing
	}
	return found, nil
}

type Content struct {
	Digest    string            `json:"digest"`
	Unchanged bool              `json:"unchanged"`
	Text      map[string]string `json:"text,omitempty"`
}

func (e Entry) Load(requested []string, previous string) (Content, error) {
	if len(requested) >= maxEntries {
		return Content{}, ErrInvalid
	}
	root, err := openRoot(e.Path)
	if err != nil {
		return Content{}, err
	}
	defer root.Close()
	names := append([]string{"SKILL.md"}, requested...)
	sort.Strings(names)
	files := make([]File, 0, len(names))
	size := 0
	for i, name := range names {
		if i > 0 && names[i-1] == name || strings.Contains("/"+name+"/", "/.git/") {
			return Content{}, ErrInvalid
		}
		f, err := readFile(root, name)
		if err != nil {
			return Content{}, err
		}
		size += f.Size
		if size > maxTotal || !utf8.Valid(f.data) || bytes.IndexByte(f.data, 0) >= 0 {
			return Content{}, ErrInvalid
		}
		if name == "SKILL.md" {
			if _, err := header(bytes.NewReader(f.data), e.Name); err != nil {
				return Content{}, err
			}
		}
		files = append(files, f)
	}
	digest := fingerprint(files)
	if digest == previous {
		return Content{Digest: digest, Unchanged: true}, nil
	}
	text := map[string]string{}
	for _, f := range files {
		text[f.Path] = string(f.data)
	}
	return Content{Digest: digest, Text: text}, nil
}

// Missing lists unmet prerequisites without executing a tool or returning
// environment variable values.
func (e Entry) Missing() []string {
	missing := []string{}
	if len(e.Platforms) > 0 {
		supported := false
		for _, name := range e.Platforms {
			if name == runtime.GOOS {
				supported = true
			}
		}
		if !supported {
			missing = append(missing, "platform:"+runtime.GOOS)
		}
	}
	for _, key := range e.Env {
		if os.Getenv(key) == "" {
			missing = append(missing, "env:"+key)
		}
	}
	for _, name := range e.Tools {
		if _, err := exec.LookPath(name); err != nil {
			missing = append(missing, "tool:"+name)
		}
	}
	return missing
}
