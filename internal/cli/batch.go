package cli

import (
	"context"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/coordination"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

type batchScope struct {
	graph    string
	parallel int
}

func missionBatch(open storeOpener, id, src, dest, auth string, timeout time.Duration, parallel int) (any, error) {
	return withStore(open, func(st store.Store) (any, error) {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		current, err := st.LoadMission(ctx, id)
		if err != nil {
			return nil, storeError(err)
		}
		if current.State != mission.Ready && current.State != mission.Verifying {
			return nil, storeError(store.ErrMissionState)
		}
		tasks, deps, err := st.Tasks(ctx, id)
		if err != nil {
			return nil, storeError(err)
		}
		scope := batchScope{mission.GraphDigest(tasks, deps), parallel}
		argv := []string{scope.graph, strconv.Itoa(parallel)}
		ws, input, err := prepareWorkspace(st, current, src, dest, "batch", auth, timeout, true, &scope, argv...)
		if err != nil {
			return nil, err
		}
		plan, err := coordination.Compile(ws.Root, tasks, deps, parallel)
		if err != nil {
			_ = ws.Remove()
			return nil, &codedError{code: ExitBlocked, kind: "invalid_plan", err: err}
		}
		m, a, _, err := st.BeginHostRun(ctx, id, current.Revision, input, argv, "batch", time.Now())
		if err != nil {
			_ = ws.Remove()
			return nil, storeError(err)
		}
		return finishControlled(ctx, st, m, a, ws, "", input, &plan)
	})
}
