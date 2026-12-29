package cli

import (
	"context"
	"errors"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/execution"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

// missionReconcile declares an active attempt lost after an operator or a
// restart has verified that its recorded process is gone. A live recorded
// process is refused with exit 3 and nothing is written.
func missionReconcile(open storeOpener, args []string) (any, error) {
	fs := newFlagSet("mission reconcile")
	id := fs.String("id", "", "mission identifier")
	attemptNumber := fs.Int("attempt", 0, "attempt number to reconcile")
	dir := fs.String("checkpoint-dir", "", "recover a staged native result without dispatch")
	force := fs.Bool("force", false, "allow unknown process liveness for unmanaged attempts only")
	if err := parseFlags(fs, args); err != nil {
		return nil, err
	}
	if *id == "" || *attemptNumber < 1 {
		return nil, usagef("mission reconcile requires --id and --attempt (>= 1)")
	}
	if *dir != "" && *force {
		return nil, usagef("checkpoint recovery does not allow --force")
	}
	return withStore(open, func(st store.Store) (any, error) {
		if *dir != "" {
			return recoverStaged(st, *id, *attemptNumber, *dir)
		}
		m, lost, event, err := st.ReconcileAttempt(context.Background(), *id, *attemptNumber, time.Now(), func(pid int, identity string) store.Liveness {
			return store.Liveness(execution.CheckLiveness(pid, identity))
		}, *force)
		if err != nil {
			return nil, storeError(err)
		}
		result := map[string]any{
			"mission": m,
			"attempt": lost,
			"event":   event,
			"outcome": string(lost.Outcome),
		}
		return result, &codedError{
			code: ExitInconsistent,
			kind: "attempt_lost",
			err:  errors.New("attempt reconciled as lost; mission interrupted"),
		}
	})
}
