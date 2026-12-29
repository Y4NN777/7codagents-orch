package cli

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/signal"
	"slices"
	"syscall"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/delivery"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

func (a *App) workflowEvents(args []string) (any, error) {
	fs := newFlagSet("workflow events")
	session := fs.String("session", "", "dispatch identifier")
	after := fs.Int("after", 0, "last consumed session sequence")
	follow := fs.Bool("follow", false, "stream committed transitions on stderr")
	var remote string
	fs.Func("remote", "remote supervision grant", func(path string) error {
		if path == "" || remote != "" {
			return errors.New("specify one nonempty grant path")
		}
		remote = path
		return nil
	})
	if err := parseFlags(fs, args); err != nil {
		return nil, err
	}
	if !mission.ValidID(*session) || *after < 0 {
		return nil, usagef("events requires a session and nonnegative cursor")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if remote != "" {
		grant, err := delivery.Load(remote)
		if err != nil {
			return nil, deliveryError(err)
		}
		return a.readEvents(ctx, *after, *follow, func() (store.DispatchTrace, error) {
			t, e := grant.Events(ctx, remote, *session)
			if e != nil {
				return t, deliveryError(e)
			}
			return t, nil
		})
	}
	return withStore(a.openStore, func(st store.Store) (any, error) {
		return a.readEvents(ctx, *after, *follow, func() (store.DispatchTrace, error) {
			t, e := st.DispatchTrace(ctx, *session)
			if e != nil {
				return t, storeError(e)
			}
			return t, nil
		})
	})
}

// Single-use dispatches have a bounded lifecycle. Re-read the complete
// prefix to detect any history replacement before emitting more events.
func (a *App) readEvents(ctx context.Context, after int, follow bool, read func() (store.DispatchTrace, error)) (any, error) {
	var prior store.DispatchTrace
	enc := json.NewEncoder(a.Stderr)
	for {
		t, err := read()
		if err != nil {
			return nil, err
		}
		n := len(prior.Events)
		if after > len(t.Events) || n > len(t.Events) || (n > 0 && (t.Contract != prior.Contract || t.Session != prior.Session || !slices.Equal(prior.Events, t.Events[:n]))) {
			return nil, storeError(store.ErrStaleRevision)
		}
		if follow {
			for _, e := range t.Events[max(n, after):] {
				if !a.jsonOutput {
					if _, err := io.WriteString(a.Stderr, renderDispatchEvent(t.Session, e)); err != nil {
						return nil, failf("stream", err)
					}
					continue
				}
				if err := enc.Encode(struct {
					Session string `json:"session"`
					store.DispatchEvent
				}{t.Session, e}); err != nil {
					return nil, failf("stream", err)
				}
			}
		}
		active := t.State == "scheduled" || t.State == "reserved" || t.State == "leased" || t.State == "reported"
		if !follow || !active {
			if follow && !a.jsonOutput {
				after = len(t.Events)
			}
			return map[string]any{"session": t.Session, "contract_digest": t.Contract, "state": t.State, "cursor": len(t.Events), "events": t.Events[after:]}, nil
		}
		prior = t
		select {
		case <-ctx.Done():
			return nil, &codedError{code: ExitBlocked, kind: "interrupted", err: ctx.Err()}
		case <-time.After(time.Second):
		}
	}
}
