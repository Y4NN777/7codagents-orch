package cli

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/delivery"
	"github.com/Y4NN777/7codagents-orch/internal/policy"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"github.com/Y4NN777/7codagents-orch/internal/store/sqlite"
	"github.com/Y4NN777/7codagents-orch/internal/workflow"
)

func TestReviewInterrupted(t *testing.T) {
	for _, where := range []string{"before", "between", "complete", "wrong"} {
		t.Run(where, func(t *testing.T) {
			db := dbPath(t)
			root := t.TempDir()
			p := policy.Profile{Version: 1, WorkspaceRoot: root, TimeoutSeconds: 5, MaxAttempts: 1, Rules: []policy.Rule{{Actor: policy.Controller, Action: policy.Invoke, Resource: "contains", Effect: policy.Allow}}}
			w := workflow.Spec{Version: 1, ID: "W", Input: "ok", Steps: []workflow.Step{{Tool: "contains", Match: "ok"}, {Tool: "contains", Match: "k"}}}
			for path, data := range map[string]any{"profile": p, "spec": w} {
				b, e := json.Marshal(data)
				if e != nil {
					t.Fatal(e)
				}
				if e = os.WriteFile(root+"/"+path, b, 0600); e != nil {
					t.Fatal(e)
				}
			}
			call := func(op string, extra ...string) (int, Envelope) {
				return runDB(t, db, append([]string{"workflow", op, "--session", "job", "--profile", root + "/profile", "--spec", root + "/spec"}, extra...)...)
			}
			code, env := call("schedule", "--worker", "--at", "2025-01-01T00:00:00Z", "--budget-nusd", "10", "--reserve-nusd", "7")
			if code != 0 {
				t.Fatal(env.Error)
			}
			l := store.Lease{Session: "job", Contract: resultMap(t, env)["contract_digest"].(string), Peer: "peer", Channel: "team", Attempt: "attempt"}
			ctx := context.Background()
			r, err := workflow.Run(ctx, p, w)
			if err != nil {
				t.Fatal(err)
			}
			r.Passed = false
			switch where {
			case "before":
				cancelled, stop := context.WithCancel(ctx)
				r, err = workflow.RunWithProvider(cancelled, p, w, nil, func() error { stop(); return nil })
				if err != context.Canceled {
					t.Fatal(err)
				}
			case "between", "wrong":
				r.Steps = r.Steps[:1]
				if where == "wrong" {
					r.Steps[0].Output = delivery.Digest([]byte("wrong"))
				}
			}
			data, err := json.Marshal(r)
			if err != nil || policy.DecodeContract(data, &workflow.Report{}) != nil {
				t.Fatalf("undeliverable report %s", data)
			}
			st, err := sqlite.Open(db)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if st != nil {
					st.Close()
				}
			})
			if err = st.Claim(ctx, l, time.Now().Unix()+20); err != nil {
				t.Fatal(err)
			}
			if err = st.ReportLease(ctx, l, data); err != nil {
				t.Fatal(err)
			}
			if err = st.Close(); err != nil {
				t.Fatal(err)
			}
			st = nil
			digest := delivery.Digest(data)
			if code, _ = call("review", "--report-digest", digest, "--output-digest", delivery.Digest([]byte("ok"))); code == 0 {
				t.Fatal("accepted as success")
			}
			code, env = call("review", "--report-digest", digest, "--failed")
			if where == "wrong" || where == "complete" {
				if code == 0 {
					t.Fatal("accepted inconsistent interruption")
				}
				return
			}
			if code != 0 {
				t.Fatal("interruption refused", env.Error)
			}
			d := resultMap(t, env)
			if d["state"] != "unverified" || d["budget"].(map[string]any)["held_nusd"] != float64(7) {
				t.Fatal(d)
			}
		})
	}
}
