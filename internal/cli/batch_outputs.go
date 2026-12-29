package cli

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"

	"github.com/Y4NN777/7codagents-orch/internal/integration"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"golang.org/x/sys/unix"
)

// Recheck every byte before writing any Git object. Only the controller's
// original workspace and flat results names can supply task output.
func readBatchOutputs(ctx context.Context, st store.Store, id, run string, names, digests map[string]string) (map[string][]byte, error) {
	attempts, err := st.Attempts(ctx, id)
	if err != nil {
		return nil, err
	}
	root := ""
	for _, a := range attempts {
		if a.RunID == run && a.Host == "batch" && a.Outcome == store.RunExited {
			root = a.Workspace
		}
	}
	if root == "" || len(names) > 32 {
		return nil, integration.ErrConflict
	}
	dir, err := unix.Open(root, unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_RDONLY, 0)
	if err != nil {
		return nil, err
	}
	defer unix.Close(dir)
	results := map[string][]byte{}
	for task, name := range names {
		if !mission.ValidID(name) {
			return nil, integration.ErrConflict
		}
		fd, err := unix.Openat2(dir, "results/"+name, &unix.OpenHow{Flags: unix.O_RDONLY | unix.O_CLOEXEC | unix.O_NONBLOCK, Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_XDEV})
		if err != nil {
			return nil, err
		}
		f := os.NewFile(uintptr(fd), name)
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
			f.Close()
			return nil, integration.ErrConflict
		}
		data, err := io.ReadAll(io.LimitReader(f, 1<<20+1))
		f.Close()
		if err != nil || len(data) > 1<<20 || fmt.Sprintf("%x", sha256.Sum256(data)) != digests[task] {
			return nil, integration.ErrConflict
		}
		results[task] = data
	}
	return results, nil
}
