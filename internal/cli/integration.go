package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/integration"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

func integrationCommand(open storeOpener, args []string) (any, error) {
	if len(args) == 0 {
		return nil, usagef("integration requires prepare, status, preview, apply, verify or rollback")
	}
	action := args[0]
	fs := newFlagSet("integration " + action)
	path := fs.String("plan", "", "version 1 or 2 integration plan")
	var token, current string
	switch action {
	case "preview", "status", "prepare":
	case "apply":
		fs.StringVar(&token, "approve", "", "reviewed plan digest")
	case "verify", "rollback":
		fs.StringVar(&current, "expect", "", "exact integration commit")
	default:
		return nil, usagef("unknown integration action")
	}
	if e := parseFlags(fs, args[1:]); e != nil {
		return nil, e
	}
	if *path == "" || action == "apply" && token == "" || (action == "rollback" || action == "verify") && current == "" {
		return nil, usagef("missing plan or approval")
	}
	f, e := os.Open(*path)
	if e != nil {
		return nil, usagef("cannot read integration plan")
	}
	defer f.Close()
	raw, e := io.ReadAll(io.LimitReader(f, 1<<20+1))
	if e != nil || len(raw) > 1<<20 {
		return nil, usagef("invalid plan size")
	}
	var p struct {
		Version int `json:"version"`
		integration.Plan
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&p) != nil || dec.Decode(new(any)) != io.EOF || !((p.Version == 1 && p.Batch == nil) || (p.Version == 2 && p.Batch != nil)) {
		return nil, usagef("invalid integration plan")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if action == "prepare" {
		if p.Batch == nil {
			return nil, usagef("prepare requires a version 2 batch plan")
		}
		if err := batchEvidence(ctx, open, &p.Plan, true); err != nil {
			return nil, &codedError{code: ExitBlocked, kind: "integration", err: err}
		}
		return map[string]any{"plan": p}, nil
	}
	check := func() error { return batchEvidence(ctx, open, &p.Plan, false) }
	if p.Batch != nil && action != "rollback" && action != "status" {
		if err := check(); err != nil {
			return nil, &codedError{code: ExitBlocked, kind: "integration", err: err}
		}
	}
	var out any
	switch action {
	case "preview":
		out, e = integration.Preview(ctx, p.Plan)
	case "status":
		out, e = integration.Status(ctx, p.Plan)
	case "apply":
		if p.Batch != nil {
			out, e = integration.ApplyBatch(ctx, p.Plan, token, check)
		} else {
			out, e = integration.Apply(ctx, p.Plan, token)
		}
	case "verify":
		out, e = integration.Verify(ctx, p.Plan, current)
		if e == nil && p.Batch != nil {
			e = check()
		}
	case "rollback":
		var id string
		id, e = integration.Rollback(ctx, p.Plan, current)
		out = map[string]any{"commit": id}
	}
	if e != nil {
		return nil, &codedError{code: ExitBlocked, kind: "integration", err: e}
	}
	return out, nil
}

// The terminal approval identifies an immutable controller receipt. Bind
// all assignment digests from that same run, never from a previous retry.
func batchEvidence(ctx context.Context, open storeOpener, p *integration.Plan, prepare bool) error {
	b := p.Batch
	if !mission.ValidID(b.Mission) || b.Receipt == "" || b.Artifact == "" {
		return integration.ErrConflict
	}
	_, err := withStore(open, func(st store.Store) (any, error) {
		trace, err := traceData(st, &b.Mission)
		if err != nil {
			return nil, err
		}
		m := trace["mission"].(mission.Mission)
		if m.State != mission.Succeeded || m.Reason != "approved receipt "+b.Receipt {
			return nil, integration.ErrConflict
		}
		run := ""
		for _, r := range trace["receipts"].([]map[string]any) {
			if r["receipt_id"] == b.Receipt && r["content"] == "matching" && r["decision"] == "READY" && r["artifact"].(map[string]any)["digest"] == b.Artifact {
				run = r["run_id"].(string)
			}
		}
		if run == "" {
			return nil, integration.ErrConflict
		}
		outputs := map[string]string{}
		names := map[string]string{}
		for _, a := range trace["assignments"].([]map[string]any) {
			if a["run_id"] != run {
				continue
			}
			task, _ := a["task_id"].(string)
			raw, _ := a["digest"].(string)
			digest, ok := strings.CutPrefix(raw, "sha256:")
			if !ok || task == "" || digest == "" || outputs[task] != "" {
				return nil, integration.ErrConflict
			}
			outputs[task] = digest
			names[task], _ = a["output"].(string)
		}
		if len(outputs) != len(trace["tasks"].([]mission.Task)) {
			return nil, integration.ErrConflict
		}
		if prepare {
			data, err := readBatchOutputs(ctx, st, b.Mission, run, names, outputs)
			if err != nil {
				return nil, err
			}
			candidate, err := integration.Prepare(ctx, *p, data)
			if err != nil {
				return nil, err
			}
			*p = candidate
		}
		return nil, integration.MatchOutputs(ctx, *p, outputs)
	})
	return err
}
