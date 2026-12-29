package contextpack

import (
	"bytes"
	"encoding/json"
	"golang.org/x/sys/unix"
	"os"
	"path/filepath"
)

// Record adds a controller-verified observation under a stable attempt ID.
// The caller supplies a trusted controller directory outside worker scope.
// Readers encounter either the old complete ledger or its replacement.
func Record(path string, v Observation) error {
	dir := filepath.Dir(path)
	d, e := os.OpenFile(dir, os.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
	if e != nil {
		return e
	}
	defer d.Close()
	if unix.Flock(int(d.Fd()), unix.LOCK_EX) != nil {
		return ErrHistory
	}
	h := &History{Workload: v.Workload, Basis: v.Basis}
	if _, e = os.Lstat(path); e == nil {
		h, e = ReadHistory(path, v.Workload, v.Basis)
		if e != nil {
			return e
		}
		for _, prior := range h.Rows {
			if prior.ID == v.ID {
				if prior == v {
					return nil
				}
				return ErrHistory
			}
		}
	} else if !os.IsNotExist(e) {
		return e
	}
	h.Rows = append(h.Rows, v)
	if e = h.validate(); e != nil {
		return e
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, row := range h.Rows {
		start := buf.Len()
		if enc.Encode(row) != nil || buf.Len() > 4<<20 || buf.Len()-start >= 65536 {
			return ErrHistory
		}
	}
	f, e := os.CreateTemp(dir, ".observations-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = buf.WriteTo(f); e == nil {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e != nil {
		return e
	}
	if closeErr != nil {
		return closeErr
	}
	if e = os.Rename(f.Name(), path); e != nil {
		return e
	}
	return d.Sync()
}
