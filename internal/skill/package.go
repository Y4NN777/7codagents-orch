// Package skill inspects portable instruction bundles without running them.
package skill

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
	"golang.org/x/sys/unix"
)

const (
	maxHeader  = 32 << 10
	maxFile    = 4 << 20
	maxTotal   = 16 << 20
	maxEntries = 512
)

var (
	ErrInvalid  = errors.New("invalid skill package")
	separator   = regexp.MustCompile(`(?m)^---\r?\n`)
	envPattern  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)
	namePattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	toolPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._+-]{0,127}$`)
)

type Metadata struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Version     string   `json:"version,omitempty"`
	Category    string   `json:"category,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	Tools       []string `json:"tools,omitempty"`
	Env         []string `json:"env,omitempty"`
	Platforms   []string `json:"platforms,omitempty"`
}
type File struct {
	Path       string `json:"path"`
	Size       int    `json:"size"`
	Executable bool   `json:"executable"`
	Digest     string `json:"digest"`
	data       []byte
}
type Package struct {
	Metadata
	Digest string `json:"digest"`
	Files  []File `json:"files"`
}

func validName(name string) bool { return len(name) <= 64 && namePattern.MatchString(name) }

func header(reader io.Reader, name string) (Metadata, error) {
	r := bufio.NewReader(io.LimitReader(reader, maxHeader))
	var raw bytes.Buffer
	for line := 0; ; line++ {
		s, err := r.ReadString('\n')
		if err != nil {
			return Metadata{}, fmt.Errorf("%w: missing or oversized frontmatter", ErrInvalid)
		}
		if strings.TrimRight(s, "\r\n") == "---" {
			if line == 0 {
				continue
			}
			break
		}
		if line == 0 {
			return Metadata{}, ErrInvalid
		}
		raw.WriteString(s)
	}
	var doc struct {
		Name        string
		Description string
		Metadata    struct {
			Version                     string
			Category                    string
			Tags, Tools, Platforms, Env []string
		}
	}
	// Avoid including untrusted YAML values in diagnostics.
	if yaml.Unmarshal(raw.Bytes(), &doc) != nil || !validName(name) || doc.Name != name || strings.TrimSpace(doc.Description) == "" || utf8.RuneCountInString(doc.Description) > 1024 {
		return Metadata{}, fmt.Errorf("%w: check name, description and metadata", ErrInvalid)
	}
	for _, list := range [][]string{doc.Metadata.Tools, doc.Metadata.Platforms} {
		for _, v := range list {
			if !toolPattern.MatchString(v) {
				return Metadata{}, ErrInvalid
			}
		}
	}
	m := doc.Metadata
	for _, key := range m.Env {
		if !envPattern.MatchString(key) {
			return Metadata{}, ErrInvalid
		}
	}
	return Metadata{Name: name, Description: strings.TrimSpace(doc.Description), Version: m.Version, Category: m.Category, Tags: m.Tags, Tools: m.Tools, Platforms: m.Platforms, Env: m.Env}, nil
}

// Keep every lookup beneath the opened package even if a path component
// changes between enumeration and read. Fail closed on unsupported kernels.
func openFile(root *os.File, rel string) (*os.File, error) {
	if !fs.ValidPath(rel) || rel == "." || strings.ContainsAny(rel, "\\\x00\r\n") || !utf8.ValidString(rel) {
		return nil, ErrInvalid
	}
	fd, err := unix.Openat2(int(root.Fd()), rel, &unix.OpenHow{Flags: unix.O_RDONLY | unix.O_CLOEXEC | unix.O_NONBLOCK, Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_XDEV})
	if err != nil {
		return nil, fmt.Errorf("%w: cannot open %q: %w", ErrInvalid, rel, err)
	}
	f := os.NewFile(uintptr(fd), rel)
	var stat unix.Stat_t
	if unix.Fstat(fd, &stat) != nil || stat.Mode&unix.S_IFMT != unix.S_IFREG || stat.Nlink != 1 || stat.Size > maxFile {
		f.Close()
		return nil, ErrInvalid
	}
	return f, nil
}
func openRoot(path string) (*os.File, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), path), nil
}

func readFile(root *os.File, rel string) (File, error) {
	f, err := openFile(root, rel)
	if err != nil {
		return File{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return File{}, err
	}
	data, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err != nil || len(data) > maxFile || int64(len(data)) != info.Size() {
		return File{}, ErrInvalid
	}
	return File{Path: rel, Size: len(data), Executable: info.Mode()&0111 != 0, Digest: fmt.Sprintf("sha256:%x", sha256.Sum256(data)), data: data}, nil
}

func fingerprint(files []File) string {
	h := sha256.New()
	for _, f := range files {
		fmt.Fprintf(h, "%d:%s:%t:%s\n", len(f.Path), f.Path, f.Executable, f.Digest)
	}
	return fmt.Sprintf("sha256:%x", h.Sum(nil))
}

func instructions(data []byte, name string) (Metadata, error) {
	boundaries := separator.FindAllIndex(data, 2)
	if len(boundaries) != 2 || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 || len(bytes.TrimSpace(data[boundaries[1][1]:])) == 0 {
		return Metadata{}, ErrInvalid
	}
	return header(bytes.NewReader(data), name)
}

// Bound directory enumeration itself. WalkDir reads a complete directory
// before invoking the callback, even if the first few entries exceed limits.
func paths(dir *os.File, prefix string, remaining *int, depth int) ([]string, error) {
	entries, err := dir.ReadDir(*remaining + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	*remaining -= len(entries)
	if *remaining < 0 || depth > 16 {
		return nil, ErrInvalid
	}
	var names []string
	for _, e := range entries {
		name := e.Name()
		if name == ".git" || !utf8.ValidString(name) || strings.ContainsAny(name, "\\\r\n") {
			return nil, ErrInvalid
		}
		rel := filepath.Join(prefix, name)
		if e.IsDir() {
			fd, err := unix.Openat2(int(dir.Fd()), name, &unix.OpenHow{Flags: unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC, Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_XDEV})
			if err != nil {
				return nil, ErrInvalid
			}
			child := os.NewFile(uintptr(fd), name)
			sub, err := paths(child, rel, remaining, depth+1)
			child.Close()
			if err != nil {
				return nil, err
			}
			names = append(names, sub...)
		} else if e.Type().IsRegular() {
			names = append(names, rel)
		} else {
			return nil, ErrInvalid
		}
	}
	return names, nil
}

// Inspect captures the exact bytes reviewed for later installation. JSON
// exposes the manifest only. Directory order and timestamps are irrelevant.
func Inspect(path string) (Package, error) {
	path = filepath.Clean(path)
	root, err := openRoot(path)
	if err != nil {
		return Package{}, err
	}
	defer root.Close()
	remaining := maxEntries
	names, err := paths(root, "", &remaining, 0)
	if err != nil {
		return Package{}, err
	}
	sort.Strings(names)
	var p Package
	total := 0
	for _, rel := range names {
		f, err := readFile(root, rel)
		if err != nil {
			return Package{}, err
		}
		total += f.Size
		if total > maxTotal {
			return Package{}, ErrInvalid
		}
		if rel == "SKILL.md" {
			p.Metadata, err = instructions(f.data, filepath.Base(path))
			if err != nil {
				return Package{}, err
			}
		}
		p.Files = append(p.Files, f)
	}
	if p.Name == "" {
		return Package{}, fmt.Errorf("%w: missing SKILL.md", ErrInvalid)
	}
	p.Digest = fingerprint(p.Files)
	return p, nil
}

// Instructions returns the exact inspected SKILL.md snapshot. No sibling
// scripts or resources are exposed to the context renderer.
func (p Package) Instructions() string {
	for _, f := range p.Files {
		if f.Path == "SKILL.md" {
			return string(f.data)
		}
	}
	return ""
}
