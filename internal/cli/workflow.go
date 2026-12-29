package cli

import (
	"context"
	"errors"
	"io"
	"os"

	"github.com/Y4NN777/7codagents-orch/internal/policy"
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
func workflowCommand(args []string) (any, error) {
	if len(args) == 0 || args[0] != "run" {
		return nil, usagef("workflow requires run")
	}
	fs := newFlagSet("workflow run")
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
	report, err := workflow.Run(context.Background(), p, w)
	switch {
	case errors.Is(err, policy.ErrDenied):
		return report, storeError(err)
	case errors.Is(err, workflow.ErrBrowser):
		return report, &codedError{code: ExitUnsupported, kind: "browser", err: err}
	case err != nil:
		return report, failf("workflow", err)
	}
	return report, nil
}
