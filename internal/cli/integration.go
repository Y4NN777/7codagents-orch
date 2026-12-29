package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/integration"
)

func integrationCommand(args []string) (any, error) {
	if len(args) == 0 {
		return nil, usagef("integration requires status, preview, apply, verify or rollback")
	}
	action := args[0]
	fs := newFlagSet("integration " + action)
	path := fs.String("plan", "", "version 1 integration plan")
	var token, current string
	switch action {
	case "preview", "status":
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
		Version int
		integration.Plan
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&p) != nil || dec.Decode(new(any)) != io.EOF || p.Version != 1 {
		return nil, usagef("invalid integration plan")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var out any
	switch action {
	case "preview":
		out, e = integration.Preview(ctx, p.Plan)
	case "status":
		out, e = integration.Status(ctx, p.Plan)
	case "apply":
		out, e = integration.Apply(ctx, p.Plan, token)
	case "verify":
		out, e = integration.Verify(ctx, p.Plan, current)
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
