package cli

import (
	"context"
	"crypto/sha256"
	"fmt"
	"github.com/Y4NN777/7codagents-orch/internal/delivery"
	"github.com/Y4NN777/7codagents-orch/internal/policy"
	"github.com/Y4NN777/7codagents-orch/internal/workflow"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestScheduleCLI(t *testing.T) {
	root := t.TempDir()
	db := dbPath(t)
	profile, spec := filepath.Join(root, "policy"), filepath.Join(root, "spec")
	write := func(path, text string) {
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(profile, fmt.Sprintf(`{"version":1,"workspace_root":%q,"timeout_seconds":5,"max_attempts":1,"rules":[{"actor":"controller","action":"invoke","resource":"contains","effect":"allow"}]}`, root))
	original := `{"version":1,"id":"W","input":"ok","steps":[{"tool":"contains","match":"ok"}]}`
	write(spec, original)
	call := func(want int, op, id string, extra ...string) Envelope {
		t.Helper()
		args := []string{"workflow", op, "--session", id}
		if op != "cancel" && op != "status" {
			args = append(args, "--profile", profile, "--spec", spec)
		}
		code, e := runDB(t, db, append(args, extra...)...)
		if code != want {
			t.Fatal(args, code, e.Error)
		}
		return e
	}
	call(ExitUsage, "schedule", "missing", "--at", "2025-01-01T00:00:00Z", "--budget-nusd", "100")
	call(0, "schedule", "limited", "--at", "2025-01-01T00:00:00Z", "--every", "1s", "--count", "3", "--budget-nusd", "100", "--reserve-nusd", "60")
	call(ExitBlocked, "wait", "limited", "--count", "3")
	if got := call(ExitBlocked, "run", "limited.2"); got.Error.Kind != "budget" {
		t.Fatal(got.Error)
	}
	for _, id := range []string{"limited.1", "limited.2", "limited.3"} {
		result := resultMap(t, call(0, "status", id))
		budget := result["budget"].(map[string]any)
		if budget["remaining_nusd"] != float64(40) || budget["held_nusd"] != float64(60) {
			t.Fatal(result)
		}
		if (result["state"] == "verified") != (id == "limited.1") {
			t.Fatal(result)
		}
	}
	call(0, "schedule", "daily", "--at", "2025-01-01T00:00:00Z", "--every", "24h", "--count", "3")
	call(0, "wait", "daily.1")
	call(ExitInconsistent, "wait", "daily.1")
	call(0, "cancel", "daily.2")
	call(ExitInconsistent, "wait", "daily.2")
	call(0, "wait", "daily.3")
	call(0, "schedule", "collision.2", "--at", "2025-01-01T00:00:00Z")
	call(ExitInconsistent, "schedule", "collision", "--at", "2025-01-01T00:00:00Z", "--every", "1h", "--count", "3")
	call(0, "schedule", "collision.1", "--at", "2025-01-01T00:00:00Z")
	call(0, "schedule", "batch", "--at", "2025-01-01T00:00:00Z", "--every", "1h", "--count", "3")
	call(0, "wait", "batch.1")
	call(0, "cancel", "batch.2")
	call(0, "wait", "batch", "--count", "3")
	call(0, "wait", "batch", "--count", "3")
	code, result := runDB(t, db, "workflow", "result", "--session", "batch.3")
	if code != 0 || resultMap(t, result)["state"] != "verified" || resultMap(t, result)["report"] == nil {
		t.Fatal("missing durable report", code, result.Error)
	}
	if resultMap(t, call(0, "status", "batch.3"))["state"] != "verified" {
		t.Fatal("series did not resume")
	}
	call(0, "schedule", "later", "--at", time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
	call(ExitInconsistent, "run", "later")
	call(0, "cancel", "later")
	call(ExitInconsistent, "wait", "later")
	call(0, "schedule", "soon", "--at", "2025-01-01T00:00:00Z")
	write(spec, `{"version":1,"id":"W","input":"ok changed","steps":[{"tool":"contains","match":"ok"}]}`)
	call(ExitInconsistent, "wait", "soon")
	write(spec, original)
	call(0, "wait", "soon")
	call(ExitInconsistent, "wait", "soon")
	if resultMap(t, call(0, "status", "soon"))["state"] != "verified" {
		t.Fatal("status")
	}
}

func TestInterruptProvider(t *testing.T) { interruptProvider(t, false) }
func TestRevokeProvider(t *testing.T)    { interruptProvider(t, true) }

func interruptProvider(t *testing.T, revoke bool) {
	if os.Getenv("ORCH_VERIFY_ISOLATION") != "1" {
		t.Skip("requires bwrap")
	}
	root := t.TempDir()
	db := dbPath(t)
	save := func(name, text string) string {
		path := filepath.Join(root, name)
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	script := "# orch-provider-v1\nsleep 7\nprintf ABC"
	adapter := save("provider", script)
	profile := save("profile", fmt.Sprintf(`{"version":1,"workspace_root":%q,"timeout_seconds":15,"max_attempts":1,"rules":[{"actor":"controller","action":"delegate","resource":"delegate.uppercase@sha256:%x","effect":"allow"}]}`, root, sha256.Sum256([]byte(script))))
	spec := save("spec", `{"version":1,"id":"W","input":"abc","steps":[{"tool":"delegate.uppercase"}]}`)
	done := make(chan int, 1)
	go func() {
		code, _ := runDB(t, db, "workflow", "run", "--session", "S", "--profile", profile, "--spec", spec, "--provider", adapter)
		done <- code
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		code, e := runDB(t, db, "workflow", "status", "--session", "S")
		if code == 0 && resultMap(t, e)["state"] == "reserved" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no reservation")
		}
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(250 * time.Millisecond)
	if revoke {
		if err := os.Remove(profile); err != nil {
			t.Fatal(err)
		}
	} else if code, e := runDB(t, db, "workflow", "cancel", "--session", "S"); code != 0 || resultMap(t, e)["state"] != "stop_requested" {
		t.Fatal(code, e)
	}
	select {
	case code := <-done:
		if code == 0 {
			t.Fatal("unexpected success")
		}
	case <-time.After(3 * time.Second):
		<-done
		t.Fatal("cancellation did not interrupt execution")
	}
	if revoke {
		code, e := runDB(t, db, "workflow", "status", "--session", "S")
		if code != 0 || resultMap(t, e)["state"] != "stop_requested" {
			t.Fatal(code, e)
		}
	}
}

func TestTimerTick(t *testing.T) {
	root, db := t.TempDir(), dbPath(t)
	profile, spec := filepath.Join(root, "policy"), filepath.Join(root, "spec")
	if e := os.WriteFile(profile, []byte(fmt.Sprintf(`{"version":1,"workspace_root":%q,"timeout_seconds":5,"max_attempts":1,"rules":[{"actor":"controller","action":"invoke","resource":"contains","effect":"allow"}]}`, root)), 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(spec, []byte(`{"version":1,"id":"W","input":"ok","steps":[{"tool":"contains","match":"ok"}]}`), 0600); e != nil {
		t.Fatal(e)
	}
	run := func(op, id string, extra ...string) map[string]any {
		t.Helper()
		args := []string{"workflow", op, "--session", id, "--profile", profile, "--spec", spec}
		code, r := runDB(t, db, append(args, extra...)...)
		if code != 0 {
			t.Fatal(op, code, r.Error)
		}
		return resultMap(t, r)
	}
	past := "2025-01-01T00:00:00Z"
	run("schedule", "later", "--at", time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
	if r := run("tick", "later"); r["executed"] != "" || r["next"] != "later" {
		t.Fatal(r)
	}
	run("schedule", "once", "--at", past)
	if r := run("tick", "once"); r["executed"] != "once" || r["next"] != "" {
		t.Fatal(r)
	}
	if r := run("tick", "once"); r["executed"] != "" {
		t.Fatal("replay", r)
	}
	run("schedule", "series", "--at", past, "--every", "1s", "--count", "3", "--budget-nusd", "10", "--reserve-nusd", "5")
	if code, _ := runDB(t, db, "workflow", "cancel", "--session", "series.2"); code != 0 {
		t.Fatal(code)
	}
	if r := run("tick", "series", "--count", "3"); r["executed"] != "series.1" || r["next"] != "series.3" {
		t.Fatal(r)
	}
	if r := run("tick", "series", "--count", "3"); r["executed"] != "series.3" || r["next"] != "" {
		t.Fatal(r)
	}
	if r := run("tick", "series", "--count", "3"); r["executed"] != "" || r["next"] != "" {
		t.Fatal(r)
	}
}

func TestRemoteSchedule(t *testing.T) {
	root, db := t.TempDir(), dbPath(t)
	profile, spec := filepath.Join(root, "policy"), filepath.Join(root, "spec")
	if e := os.WriteFile(profile, []byte(fmt.Sprintf(`{"version":1,"workspace_root":%q,"timeout_seconds":5,"max_attempts":1,"rules":[{"actor":"controller","action":"invoke","resource":"contains","effect":"allow"}]}`, root)), 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(spec, []byte(`{"version":1,"id":"W","input":"ok","steps":[{"tool":"contains","match":"ok"}]}`), 0600); e != nil {
		t.Fatal(e)
	}
	run := func(want int, op string, extra ...string) {
		t.Helper()
		args := []string{"workflow", op, "--session", "external", "--profile", profile, "--spec", spec}
		code, r := runDB(t, db, append(args, extra...)...)
		if code != want {
			t.Fatal(op, code, r.Error)
		}
	}
	run(ExitUsage, "schedule", "--worker", "--at", "2025-01-01T00:00:00Z")
	run(0, "schedule", "--worker", "--at", "2025-01-01T00:00:00Z", "--budget-nusd", "10", "--reserve-nusd", "5")
	run(ExitInconsistent, "run")
	run(ExitInconsistent, "tick")
	run(ExitUsage, "work")
}

func TestReviewEvidence(t *testing.T) {
	spec := workflow.Spec{Version: 1, ID: "W", Input: "ok", Steps: []workflow.Step{{Tool: "contains", Match: "ok"}}}
	profile := policy.Profile{Version: 1, WorkspaceRoot: t.TempDir(), TimeoutSeconds: 10, MaxAttempts: 1, Rules: []policy.Rule{{Actor: policy.Controller, Action: policy.Invoke, Resource: "contains", Effect: policy.Allow}}}
	report, e := workflow.Run(context.Background(), profile, spec)
	if e != nil {
		t.Fatal(e)
	}
	expected := delivery.Digest([]byte("ok"))
	if !matchesReview(spec, report, "", expected) {
		t.Fatal("matching evidence")
	}
	if matchesReview(spec, report, "", delivery.Digest([]byte("other"))) {
		t.Fatal("changed output")
	}
	report.Steps[0].Input = delivery.Digest([]byte("other"))
	if matchesReview(spec, report, "", expected) {
		t.Fatal("substituted input")
	}
	report.Steps[0].Input = expected
	report.Steps[0].Tool = "excludes"
	if matchesReview(spec, report, "", expected) {
		t.Fatal("substituted tool")
	}
}

func TestWorkflowSettle(t *testing.T) {
	db := dbPath(t)
	root := t.TempDir()
	profile, spec := filepath.Join(root, "policy"), filepath.Join(root, "spec")
	if e := os.WriteFile(profile, []byte(fmt.Sprintf(`{"version":1,"workspace_root":%q,"timeout_seconds":5,"max_attempts":1,"rules":[{"actor":"controller","action":"invoke","resource":"contains","effect":"allow"}]}`, root)), 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(spec, []byte(`{"version":1,"id":"W","input":"ok","steps":[{"tool":"contains","match":"ok"}]}`), 0600); e != nil {
		t.Fatal(e)
	}
	call := func(want int, op string, extra ...string) Envelope {
		t.Helper()
		code, r := runDB(t, db, append([]string{"workflow", op, "--session", "job"}, extra...)...)
		if code != want {
			t.Fatal(op, code, r.Error)
		}
		return r
	}
	call(0, "schedule", "--profile", profile, "--spec", spec, "--at", "2025-01-01T00:00:00Z", "--budget-nusd", "100", "--reserve-nusd", "70")
	call(0, "tick", "--profile", profile, "--spec", spec)
	r := resultMap(t, call(0, "result"))
	path := filepath.Join(root, "receipt")
	if e := os.WriteFile(path, []byte("private billing reference"), 0600); e != nil {
		t.Fatal(e)
	}
	args := []string{"--contract-digest", r["contract_digest"].(string), "--report-digest", r["report_digest"].(string), "--receipt", path}
	call(ExitUsage, "settle", args...)
	for range 2 {
		d := resultMap(t, call(0, "settle", append(args, "--charged-nusd", "0")...))
		b := d["budget"].(map[string]any)
		if b["held_nusd"] != float64(0) || b["remaining_nusd"] != float64(100) || d["charge"].(map[string]any)["source_digest"] != delivery.Digest([]byte("private billing reference")) {
			t.Fatal(d)
		}
	}
	call(ExitInconsistent, "settle", append(args, "--charged-nusd", "1")...)
}

func TestReviewFailureEvidence(t *testing.T) {
	spec := workflow.Spec{Version: 1, ID: "W", Input: "bad", Steps: []workflow.Step{{Tool: "contains", Match: "ok"}}}
	profile := policy.Profile{Version: 1, WorkspaceRoot: t.TempDir(), TimeoutSeconds: 10, MaxAttempts: 1, Rules: []policy.Rule{{Actor: policy.Controller, Action: policy.Invoke, Resource: "contains", Effect: policy.Allow}}}
	report, e := workflow.Run(context.Background(), profile, spec)
	if e == nil || report.Passed {
		t.Fatal("expected failing check")
	}
	if !matchesFailure(spec, report, "") {
		t.Fatal("negative report could not be reviewed")
	}
	report.Passed = true
	if matchesFailure(spec, report, "") {
		t.Fatal("success accepted as failure")
	}
}
