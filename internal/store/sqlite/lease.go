package sqlite

import (
	"context"
	"database/sql"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

func (s *DB) ScheduleRemote(ctx context.Context, id, contract string, first, interval int64, count int, ceiling, reserve int64) ([]store.Dispatch, error) {
	if reserve <= 0 || ceiling < reserve {
		return nil, store.ErrBudget
	}
	return s.schedule(ctx, id, contract, first, interval, count, ceiling, reserve, true)
}

// A claim is never reissued. Expiry removes the right to publish, not
// the budget hold or the evidence of an attempted external execution.
func (s *DB) Claim(ctx context.Context, l store.Lease, until int64) error {
	if l.Peer == "" || !mission.ValidID(l.Channel) || !mission.ValidID(l.Attempt) {
		return store.ErrInvalidRun
	}
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		if e := changed(tx.ExecContext(ctx, `UPDATE dispatches SET state='leased',updated=? WHERE session=? AND contract=? AND state='scheduled' AND remote=1 AND series IS NOT NULL AND due<=unixepoch() AND ? BETWEEN unixepoch()+1 AND unixepoch()+30`, formatTime(time.Now()), l.Session, l.Contract, until)); e != nil {
			return e
		}
		if e := checkAllowance(ctx, tx, l.Session); e != nil {
			return e
		}
		return changed(tx.ExecContext(ctx, `INSERT INTO dispatch_leases VALUES(?,?,?,?,?) ON CONFLICT DO NOTHING`, l.Session, l.Peer, l.Channel, l.Attempt, until))
	})
}

func (s *DB) Renew(ctx context.Context, l store.Lease, until int64) error {
	return changed(s.db.ExecContext(ctx, `UPDATE dispatch_leases SET expires=? WHERE session=? AND peer=? AND channel=? AND attempt=? AND expires>unixepoch() AND ? BETWEEN unixepoch()+1 AND unixepoch()+30 AND EXISTS(SELECT 1 FROM dispatches d WHERE d.session=dispatch_leases.session AND d.contract=? AND d.state='leased')`, until, l.Session, l.Peer, l.Channel, l.Attempt, until, l.Contract))
}

// Remote evidence awaits review. An identical retransmission only
// acknowledges an already durable report and never changes its contents.
func (s *DB) ReportLease(ctx context.Context, l store.Lease, data []byte) error {
	if len(data) == 0 || len(data) > 65536 {
		return store.ErrInvalidRun
	}
	return changed(s.db.ExecContext(ctx, `UPDATE dispatches SET state=CASE WHEN state='leased' THEN 'reported' ELSE state END,report=?,updated=CASE WHEN state='leased' THEN ? ELSE updated END
 WHERE session=? AND contract=? AND EXISTS(SELECT 1 FROM dispatch_leases l WHERE l.session=dispatches.session AND peer=? AND channel=? AND attempt=? AND
 ((state='leased' AND expires>unixepoch() AND report IS NULL) OR (state IN ('reported','verified','unverified') AND report=?)))`, string(data), formatTime(time.Now()), l.Session, l.Contract, l.Peer, l.Channel, l.Attempt, string(data)))
}

// ReviewLease is a local owner operation. The worker socket has no
// transition to verified. Compare the actual reviewed bytes atomically.
func (s *DB) ReviewLease(ctx context.Context, id, contract string, data []byte) error {
	return changed(s.db.ExecContext(ctx, `UPDATE dispatches SET state=CASE WHEN json_extract(report,'$.passed')=1 THEN 'verified' ELSE 'unverified' END,updated=? WHERE session=? AND contract=? AND remote=1 AND state='reported' AND report=? AND json_type(report,'$.passed') IN ('true','false')`, formatTime(time.Now()), id, contract, string(data)))
}
