package cli

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"syscall"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

// Only the operator reconciles a final billing line. The evidence file
// stays on the operator's machine. Never infer a zero from a missing flag.
func (a *App) settleWorkflow(args []string) (any, error) {
	fs := newFlagSet("workflow settle")
	var c store.Charge
	fs.StringVar(&c.Session, "session", "", "completed dispatch")
	fs.StringVar(&c.Contract, "contract-digest", "", "reviewed contract digest")
	fs.StringVar(&c.Report, "report-digest", "", "reviewed report digest")
	fs.Int64Var(&c.Amount, "charged-nusd", -1, "final charge in billionths of a US dollar")
	path := fs.String("receipt", "", "local evidence for this specific charge")
	if e := parseFlags(fs, args); e != nil {
		return nil, e
	}
	if !mission.ValidID(c.Session) || c.Contract == "" || c.Report == "" || c.Amount < 0 || *path == "" {
		return nil, usagef("settle requires --session, --contract-digest, --report-digest, --charged-nusd and --receipt")
	}
	source, err := billingDigest(*path)
	if err != nil {
		return nil, err
	}
	c.Source = source
	return withStore(a.openStore, func(st store.Store) (any, error) {
		ctx := context.Background()
		if e := st.SettleDispatch(ctx, c); e != nil {
			return nil, storeError(e)
		}
		return st.Dispatch(ctx, c.Session)
	})
}

func billingDigest(path string) (string, error) {
	f, e := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if e != nil {
		return "", usagef("cannot read billing evidence")
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > 1<<20 {
		return "", usagef("provide one nonempty billing record up to 1 MiB")
	}
	h := sha256.New()
	if n, e := io.Copy(h, io.LimitReader(f, (1<<20)+1)); e != nil || n != info.Size() {
		return "", usagef("billing evidence read failed")
	}

	return fmt.Sprintf("sha256:%x", h.Sum(nil)), nil
}

func missionSettle(open storeOpener, args []string) (any, error) {
	fs := newFlagSet("mission settle")
	id := fs.String("id", "", "mission identifier")
	run := fs.String("run", "", "terminal native run ID")
	binding := fs.String("binding", "", "reviewed binding from mission budget --details")
	amount := fs.Int64("charged-nusd", -1, "final charge in billionths of a US dollar")
	path := fs.String("receipt", "", "local evidence for this specific charge")
	if err := parseFlags(fs, args); err != nil {
		return nil, err
	}
	if !mission.ValidID(*id) || *run == "" || *binding == "" || *amount < 0 || *path == "" {
		return nil, usagef("settle requires --id, --run, --binding, --charged-nusd and --receipt")
	}
	source, err := billingDigest(*path)
	if err != nil {
		return nil, err
	}
	return withStore(open, func(st store.Store) (any, error) {
		ctx := context.Background()
		if err := st.SettleNative(ctx, *id, *run, *binding, source, *amount); err != nil {
			return nil, storeError(err)
		}
		return nativeBudget(st, *id, true)
	})
}
