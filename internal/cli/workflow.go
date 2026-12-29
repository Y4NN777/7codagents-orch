package cli

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"io"
	"os"

	"github.com/Y4NN777/7codagents-orch/internal/policy"
	"github.com/Y4NN777/7codagents-orch/internal/provider"
	"github.com/Y4NN777/7codagents-orch/internal/workflow"
)

func contractFile(path string, max int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, failf("contract", err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, failf("contract", err)
	}
	if int64(len(data)) > max {
		return nil, usagef("contract too large")
	}
	return data, nil
}
func (a *App) workflowCommand(args []string) (any, error) {
	if len(args) > 0 && args[0] == "status" {
		fs := newFlagSet("workflow status")
		session := fs.String("session", "", "dispatch identifier")
		if err := parseFlags(fs, args[1:]); err != nil {
			return nil, err
		}
		if !mission.ValidID(*session) {
			return nil, usagef("status requires --session")
		}
		return withStore(a.openStore, func(st store.Store) (any, error) {
			d, err := st.Dispatch(context.Background(), *session)
			if err != nil {
				return nil, storeError(err)
			}
			return d, nil
		})
	}
	if len(args) == 0 || args[0] != "run" {
		return nil, usagef("workflow requires run")
	}
	fs := newFlagSet("workflow run")
	session := fs.String("session", "", "single-use dispatch identifier")
	script := fs.String("provider", "", "trusted v1 provider file")
	profile := fs.String("profile", "", "controller policy")
	spec := fs.String("spec", "", "workflow JSON")
	if err := parseFlags(fs, args[1:]); err != nil {
		return nil, err
	}
	if *profile == "" || *spec == "" {
		return nil, usagef("workflow run requires --profile --spec")
	}
	raw, err := contractFile(*profile, 65536)
	if err != nil {
		return nil, err
	}
	p, err := policy.Parse(raw)
	if err != nil {
		return nil, usagef("invalid profile")
	}
	raw, err = contractFile(*spec, 1<<20)
	if err != nil {
		return nil, err
	}
	var w workflow.Spec
	if policy.DecodeContract(raw, &w) != nil {
		return nil, usagef("invalid workflow")
	}
	var adapter *provider.Adapter
	if *script != "" {
		data, readErr := contractFile(*script, 65536)
		a, err := provider.New(data)
		if readErr != nil || err != nil {
			return nil, &codedError{code: ExitUnsupported, kind: "provider", err: provider.ErrUnavailable}
		}
		adapter = &a
	}
	if *session != "" || adapter != nil {
		if !mission.ValidID(*session) {
			return nil, usagef("provider requires --session")
		}
		return withStore(a.openStore, func(st store.Store) (any, error) {
			ctx := context.Background()
			fingerprint := ""
			if adapter != nil {
				fingerprint = adapter.Fingerprint()
			}
			raw, err := json.Marshal([]any{p, w, fingerprint})
			if err != nil {
				return nil, err
			}
			contract := fmt.Sprintf("sha256:%x", sha256.Sum256(raw))
			reserved := false
			report, err := workflow.RunWithProvider(ctx, p, w, adapter, func() error {
				if err := st.Reserve(ctx, *session, contract); err != nil {
					return storeError(err)
				}
				reserved = true
				return nil
			})
			if reserved {
				if saveErr := st.FinishDispatch(ctx, *session, contract, err == nil && report.Passed); saveErr != nil {
					return report, storeError(saveErr)
				}
			}
			var coded *codedError
			if errors.As(err, &coded) {
				return report, err
			}
			return workflowResult(report, err)
		})
	}
	return workflowResult(workflow.Run(context.Background(), p, w))
}

func workflowResult(report workflow.Report, err error) (any, error) {
	switch {
	case errors.Is(err, policy.ErrDenied):
		return report, storeError(err)
	case errors.Is(err, provider.ErrUnavailable):
		return report, &codedError{code: ExitUnsupported, kind: "provider", err: err}
	case errors.Is(err, workflow.ErrBrowser):
		return report, &codedError{code: ExitUnsupported, kind: "browser", err: err}
	case err != nil:
		return report, failf("workflow", err)
	}
	return report, nil
}
