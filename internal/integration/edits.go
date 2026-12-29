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
