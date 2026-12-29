package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/Y4NN777/7codagents-orch/internal/contextpack"
	"io"
)

// Learn only from complete audited series. Classify initial turns as full
// even if the caller planned to resume using a different strategy.
func learn(in io.Reader, out io.Writer, workload string) error {
	const limit = 4 << 20
	data, e := io.ReadAll(io.LimitReader(in, limit+1))
	if e != nil || len(data) > limit {
		return contextpack.ErrHistory
	}
	var audit func(io.Reader, io.Writer) error
	switch workload {
	case "catalog":
		audit = auditLong
	case "catalog-session":
		audit = auditSessions
	default:
		return contextpack.ErrHistory
	}
	if e = audit(bytes.NewReader(data), io.Discard); e != nil {
		return e
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	enc := json.NewEncoder(out)
	for i := 1; dec.More(); i++ {
		var s sessionRecord
		if e = dec.Decode(&s); e != nil {
			return e
		}
		row := contextpack.Observation{ID: fmt.Sprintf("%s-%d", workload, i), Workload: workload, Verified: s.Status == "passed", Mode: "full"}
		if workload == "catalog" {
			row.Format = s.Long.Selected
		} else {
			row.Format = s.Format
			if s.Turn > 1 {
				row.Mode = s.Arm
				if row.Mode == "full" {
					row.Mode = "resend"
				} else if row.Mode == "ranked" {
					row.Mode = "delta"
				}
			}
		}
		if s.Provider == "codex" {
			row.Model, row.Basis, row.USD = "gpt-5.6-luna", "estimated", *s.EstimatedUSD
		} else {
			row.Model, row.Basis, row.USD = "claude-haiku-4-5-20251001", "reported", *s.ReportedUSD
		}
		if e = enc.Encode(row); e != nil {
			return e
		}
	}
	return nil
}
