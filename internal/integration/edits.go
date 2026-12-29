package integration

import (
	"bytes"
	"encoding/json"
	"strings"
)

// Explicit opt-in keeps every possible single-path v1 output literal.
const editFormat = "bundle-v2"

type editFile struct {
	Path   string `json:"path"`
	Before string `json:"before"`
	Mode   string `json:"mode"`
	Data   []byte `json:"data"`
}
type editBundle struct {
	Version int        `json:"version"`
	Files   []editFile `json:"files"`
}

func beforeFile(meta string) (string, error) {
	if meta == "" {
		return "absent", nil
	}
	mode, blob, ok := strings.Cut(meta, " blob ")
	if !ok || (mode != "100644" && mode != "100755") || !oid.MatchString(blob) {
		return "", ErrConflict
	}
	return mode + ":" + blob, nil
}

func encodeEdits(files []editFile) ([]byte, error) {
	return json.Marshal(editBundle{Version: 2, Files: files})
}

func decodeEdits(paths []string, data []byte, base map[string]string) ([]editFile, error) {
	var bundle editBundle
	if len(paths) == 0 || len(paths) > maxBatchPaths || len(data) > maxBatchOutput || json.Unmarshal(data, &bundle) != nil || bundle.Version != 2 || len(bundle.Files) != len(paths) {
		return nil, ErrConflict
	}
	seen := map[string]bool{}
	for i, f := range bundle.Files {
		before, err := beforeFile(base[f.Path])
		if err != nil || f.Before != before || f.Path != paths[i] || !validPath(f.Path) || seen[f.Path] {
			return nil, ErrConflict
		}
		seen[f.Path] = true
		switch f.Mode {
		case "delete":
			if f.Data != nil || before == "absent" {
				return nil, ErrConflict
			}
		case "100644", "100755":
			if f.Data == nil {
				return nil, ErrConflict
			}
		default:
			return nil, ErrConflict
		}
	}
	canonical, err := encodeEdits(bundle.Files)
	if err != nil || !bytes.Equal(canonical, data) {
		return nil, ErrConflict
	}
	return bundle.Files, nil
}

// FileReview shows the exact Git identity on both sides without copying contents.
type FileReview struct {
	Task, Path, Before, After string
}

func reviewEdit(task, path string, base, files map[string]string) (FileReview, error) {
	before, err := beforeFile(base[path])
	if err != nil {
		return FileReview{}, err
	}
	after, err := beforeFile(files[path])
	if err != nil || before == after {
		return FileReview{}, ErrConflict
	}
	return FileReview{task, path, before, after}, nil
}

func taskEdits(c Change, data []byte, base map[string]string) ([]editFile, error) {
	switch c.Format {
	case editFormat:
		return decodeEdits(c.Paths, data, base)
	case "":
		files, err := decodeOutput(c.Paths, data)
		if err != nil {
			return nil, err
		}
		edits := make([]editFile, 0, len(files))
		for _, f := range files {
			if strings.HasPrefix(base[f.Path], "100755 ") {
				return nil, ErrConflict
			}
			edits = append(edits, editFile{Path: f.Path, Mode: "100644", Data: f.Data})
		}
		return edits, nil
	default:
		return nil, ErrConflict
	}
}

// Reconstruct from immutable trees, including deleted paths, rather than
// trusting any mode or prior blob supplied by the plan.
func (r repo) editOutput(c Change, base, files map[string]string) ([]byte, error) {
	var parts []editFile
	size := 0
	for _, path := range c.Paths {
		review, err := reviewEdit(c.Task, path, base, files)
		if err != nil {
			return nil, err
		}
		edit := editFile{Path: path, Before: review.Before, Mode: "delete"}
		if review.After != "absent" {
			mode, blob, _ := strings.Cut(review.After, ":")
			raw, err := r.git("", "cat-file", "blob", blob)
			size += len(raw)
			if err != nil || size > maxBatchOutput {
				return nil, ErrConflict
			}
			edit.Mode, edit.Data = mode, []byte(raw)
		}
		parts = append(parts, edit)
	}
	data, err := encodeEdits(parts)
	if err != nil {
		return nil, err
	}
	if _, err = decodeEdits(c.Paths, data, base); err != nil {
		return nil, err
	}
	return data, nil
}
