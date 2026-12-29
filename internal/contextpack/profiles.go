package contextpack

import (
	"golang.org/x/sys/unix"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// Input is operator-selected data. Its body never enters the run manifest.
type Input struct{ ID, Body string }

func localFile(path string, limit int64) ([]byte, error) {
	f, e := os.OpenFile(path, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Size() > limit {
		return nil, ErrRequired
	}
	b, e := io.ReadAll(io.LimitReader(f, limit+1))
	if e != nil || int64(len(b)) > limit || !utf8.Valid(b) {
		return nil, ErrRequired
	}
	return b, nil
}

// Profiles loads just the two context documents in a trusted, explicitly
// selected directory. Do not scan the home directory or infer consent.
func Profiles(root string) ([]Input, error) {
	if root == "" {
		return nil, ErrRequired
	}
	var inputs []Input
	for _, name := range []string{"engineer", "project"} {
		b, e := localFile(filepath.Join(root, name+".md"), 8192)
		if e != nil || strings.TrimSpace(string(b)) == "" {
			return nil, ErrRequired
		}
		inputs = append(inputs, Input{"profile-" + name, string(b)})
	}
	return inputs, nil
}
