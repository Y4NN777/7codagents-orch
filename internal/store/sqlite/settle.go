package sqlite

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"math"
	"regexp"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/store"
)

// A charge can exceed the original hold. Keep the deficit visible and
// refuse further admissions. An identical receipt is safe after a crash.
func (s *DB) SettleDispatch(ctx context.Context, c store.Charge) error {
	hash := regexp.MustCompile("^sha256:[0-9a-f]{64}$")
	if c.Amount < 0 || !hash.MatchString(c.Source) || !hash.MatchString(c.Report) || !hash.MatchString(c.Contract) {
		return store.ErrInvalidRun
	}
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		var raw string
		var total int64
		e := tx.QueryRowContext(ctx, `SELECT report,`+billed+` FROM dispatches d JOIN dispatch_budgets b ON d.series=b.series WHERE d.session=? AND d.contract=? AND d.state IN ('verified','unverified') AND report IS NOT NULL`, c.Session, c.Contract).Scan(&raw, &total)
		if e == sql.ErrNoRows {
			return store.ErrStaleRevision
		}
		if e != nil {
			return e
		}
		if fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(raw))) != c.Report {
			return store.ErrVerification
		}
		var amount int64
		var source string
		e = tx.QueryRowContext(ctx, "SELECT amount,source_digest FROM dispatch_charges WHERE dispatch_id=?", c.Session).Scan(&amount, &source)
		if e == nil {
			if amount == c.Amount && source == c.Source {
				return nil
			}
			return store.ErrStaleRevision
		}
		if e != sql.ErrNoRows {
			return e
		}
		if c.Amount > math.MaxInt64-total {
			return store.ErrBudget
		}
		return changed(tx.ExecContext(ctx, `INSERT INTO dispatch_charges SELECT ?,?,?,?,? WHERE NOT EXISTS(SELECT 1 FROM native_charges WHERE source_digest=?) ON CONFLICT DO NOTHING`, c.Session, c.Report, c.Source, c.Amount, formatTime(time.Now()), c.Source))
	})
}

// SettleNative serializes final billing with launch admission. Never
// overwrite observed costs or count an operator's receipt more than once.
func (s *DB) SettleNative(ctx context.Context, missionID, runID, binding, source string, amount int64) error {
	if amount < 0 || !regexp.MustCompile("^sha256:[0-9a-f]{64}$").MatchString(source) || binding == "" {
		return store.ErrInvalidRun
	}
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		turns, err := nativeTurns(ctx, tx, missionID)
		if err != nil {
			return err
		}
		for i := range turns {
			n := &turns[i]
			if n.RunID != runID {
				continue
			}
			if n.Binding(missionID) != binding {
				return store.ErrStaleRevision
			}
			if n.Bill != nil {
				if n.Bill.Amount == amount && n.Bill.Source == source {
					return nil
				}
				return store.ErrStaleRevision
			}
			n.Bill = &store.NativeBill{Amount: amount, Source: source, Settled: formatTime(time.Now())}
			if _, err := store.ProjectNativeBudget(missionID, turns, false); err != nil {
				return err
			}
			return changed(tx.ExecContext(ctx, `INSERT INTO native_charges(operation,binding,source_digest,amount,settled)
 SELECT ?,?,?,?,? WHERE NOT EXISTS(SELECT 1 FROM dispatch_charges WHERE source_digest=?) ON CONFLICT DO NOTHING`,
				n.Operation, binding, source, amount, n.Bill.Settled, source))
		}
		return store.ErrStaleRevision
	})
}
