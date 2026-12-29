package integration

import (
	"bytes"
	"encoding/json"
)

const maxBatchOutput = 1 << 20
const maxBatchPaths = 64

type batchFile struct {
	Path string `json:"path"`
	Data []byte `json:"data"`
}
type bundle struct {
	Version int         `json:"version"`
	Files   []batchFile `json:"files"`
}

// One path retains the original byte-for-byte contract. Multiple paths
// use a unique encoding so verification can reconstruct the exact approved
// task output solely from the immutable Git tree and reviewed path order.
func encodeOutput(files []batchFile) ([]byte, error) {
	if len(files) == 1 {
		return files[0].Data, nil
	}
	return json.Marshal(bundle{Version: 1, Files: files})
}

func decodeOutput(paths []string, data []byte) ([]batchFile, error) {
	if len(data) > maxBatchOutput || len(paths) == 0 || len(paths) > maxBatchPaths {
		return nil, ErrConflict
	}
	if len(paths) == 1 {
		return []batchFile{{paths[0], data}}, nil
	}
	var b bundle
	if json.Unmarshal(data, &b) != nil || b.Version != 1 || len(b.Files) != len(paths) {
		return nil, ErrConflict
	}
	for i, f := range b.Files {
		if f.Path != paths[i] || f.Data == nil {
			return nil, ErrConflict
		}
	}
	canonical, err := encodeOutput(b.Files)
	if err != nil || !bytes.Equal(data, canonical) {
		return nil, ErrConflict
	}
	return b.Files, nil
}
