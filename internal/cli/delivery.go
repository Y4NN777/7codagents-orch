package cli

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/delivery"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"github.com/Y4NN777/7codagents-orch/internal/workflow"
)

func deliveryError(e error) error {
	kind := "delivery_refused"
	if errors.Is(e, delivery.ErrUnknown) {
		kind = "delivery_unconfirmed"
	}
	return &codedError{code: ExitBlocked, kind: kind, err: e}
}

func (a *App) channelCommand(args []string) (any, error) {
	op := args[0]
	fs := newFlagSet("workflow " + op)
	channel := fs.String("channel", "", "grant file or inbox channel name")
	var session, listen string
	var follow, ready bool
	switch op {
	case "inbox":
		fs.StringVar(&session, "session", "", "session ID")
	case "receive":
		fs.StringVar(&listen, "listen", "", "explicit local address and port")
	case "deliver":
		fs.BoolVar(&ready, "ready", false, "send terminal reports and list pending and unresolved sessions without waiting")
		fs.BoolVar(&follow, "follow", false, "wait for scheduled sessions")
	}
	if err := parseFlags(fs, args[1:]); err != nil {
		return nil, err
	}
	if ready && follow {
		return nil, usagef("choose either --ready or --follow")
	}
	if *channel == "" || op == "inbox" && (!mission.ValidID(*channel) || !mission.ValidID(session)) {
		return nil, usagef("invalid delivery channel or session")
	}
	if op == "receive" {
		host, port, e := net.SplitHostPort(listen)
		if e != nil || net.ParseIP(host) == nil || port == "" {
			return nil, usagef("receive requires --listen IP:port")
		}
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	return withStore(a.openStore, func(st store.Store) (any, error) {
		if op == "inbox" {
			b, e := st.Inbox(ctx, *channel, session)
			if e != nil {
				return nil, storeError(e)
			}
			return json.RawMessage(b), nil
		}
		c, e := delivery.Load(*channel)
		if e != nil {
			return nil, deliveryError(e)
		}
		if op == "receive" {
			ln, e := net.Listen("tcp", listen)
			if e != nil {
				return nil, deliveryError(delivery.ErrDenied)
			}
			defer ln.Close()
			if e = delivery.Serve(ctx, ln, *channel, st); e != nil {
				return nil, deliveryError(e)
			}
			return map[string]any{"stopped": true}, nil
		}
		return deliverSessions(ctx, st, *channel, c, follow, ready)
	})
}

// Terminal reports themselves form the durable queue. An interrupted
// sender replays the same canonical messages without re-running any tools.
func deliverSessions(ctx context.Context, st store.Store, path string, c delivery.Config, follow, ready bool) (any, error) {
	if c.Mode != "" && c.Mode != "deliver" {
		return nil, deliveryError(delivery.ErrDenied)
	}
	receipts := map[string]string{}
	for {
		pending := []string{}
		unresolved := map[string]string{}
		for _, id := range c.Sessions {
			if receipts[id] != "" {
				continue
			}
			d, e := st.Dispatch(ctx, id)
			if e != nil {
				return nil, storeError(e)
			}
			if d.Contract != c.Contract {
				return nil, deliveryError(delivery.ErrDenied)
			}
			switch d.State {
			case "cancelled":
				receipts[id] = "cancelled"
				continue
			case "scheduled", "reserved", "leased", "reported":
				pending = append(pending, id)
				continue
			case "unknown", "stop_requested":
				if !ready {
					return nil, deliveryError(delivery.ErrDenied)
				}
				unresolved[id] = d.State
				continue
			case "verified", "unverified":
			default:
				return nil, deliveryError(delivery.ErrDenied)
			}
			b, e := st.DispatchReport(ctx, id)
			if e != nil {
				return nil, storeError(e)
			}
			var report workflow.Report
			if json.Unmarshal(b, &report) != nil || report.Passed != (d.State == "verified") {
				return nil, storeError(store.ErrStaleRevision)
			}
			m := delivery.Message{Version: 1, Channel: c.Channel, Session: id, State: d.State, Contract: d.Contract, Workflow: report.Digest, Report: delivery.Digest(b)}
			ack, e := c.Send(ctx, path, m)
			if e != nil {
				return nil, deliveryError(e)
			}
			receipts[id] = ack
		}
		if ready {
			if !c.Current(path) {
				return nil, deliveryError(delivery.ErrDenied)
			}
			return map[string]any{"receipts": receipts, "pending": pending, "unresolved": unresolved}, nil
		}
		if len(pending) == 0 {
			return map[string]any{"receipts": receipts}, nil
		}
		if !follow {
			return nil, deliveryError(delivery.ErrDenied)
		}
		select {
		case <-ctx.Done():
			return nil, deliveryError(delivery.ErrUnknown)
		case <-time.After(time.Second):
			if !c.Current(path) {
				return nil, deliveryError(delivery.ErrDenied)
			}
		}
	}
}
