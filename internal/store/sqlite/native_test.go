package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestManagedBudget(t *testing.T) {
	ctx := context.Background()
	db, path := openTemp(t)
	readyMission(t, db, "M")
	spec := store.NativeReservation{Operation: "first", Assignment: "edit", Model: "model", Limit: 1000, Reserve: 700}
	input := store.HostWorkspace{Root: "/work", Digest: "before", Native: &spec}
	_, a, _, e := db.BeginHostRun(ctx, "M", 2, input, nil, "codex", at)
	if e != nil {
		t.Fatal(e)
	}
	if e = db.RecordNativeSession(ctx, "M", a.RunID, "native"); e != nil {
		t.Fatal(e)
	}
	cost := int64(450)
	_, _, _, e = db.FinishRun(ctx, "M", a.RunID, store.RunResult{Outcome: store.RunExited, Native: &store.NativeResult{Artifact: "after", Cost: &cost}}, at)
	if e != nil {
		t.Fatal(e)
	}
	db.Close()
	db, e = Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	spec.Operation = "second"
	spec.Generation = 1
	spec.Session = "native"
	input.Digest = "after"
	if _, _, _, e = db.BeginHostRun(ctx, "M", 4, input, nil, "codex", at); !errors.Is(e, store.ErrBudget) {
		t.Fatal("budget", e)
	}
	if _, _, _, e = db.BeginHostRun(ctx, "M", 4, store.HostWorkspace{Root: "/work"}, nil, "codex", at); e == nil {
		t.Fatal("bypass")
	}
	spec.Reserve = 550
	input.Digest = "drift"
	if _, _, _, e = db.BeginHostRun(ctx, "M", 4, input, nil, "codex", at); e == nil {
		t.Fatal("artifact drift")
	}
	input.Digest = "after"
	_, a, _, e = db.BeginHostRun(ctx, "M", 4, input, nil, "codex", at)
	if e != nil || a.Attempt != 2 {
		t.Fatal(a, e)
	}
	if e = db.RecordNativeSession(ctx, "M", a.RunID, "native"); e != nil {
		t.Fatal(e)
	}
	if _, _, _, e = db.FinishRun(ctx, "M", a.RunID, store.RunResult{Outcome: store.RunExited, Native: &store.NativeResult{Artifact: "done"}}, at); e != nil {
		t.Fatal(e)
	}
	turns, e := db.NativeTurns(ctx, "M")
	if e != nil || len(turns) != 2 || turns[1].Cost != nil || *turns[0].Cost != 450 {
		t.Fatal(turns, e)
	}
	spec.Generation++
	spec.Operation = "third"
	input.Digest = "done"
	spec.Reserve = 1
	if _, _, _, e = db.BeginHostRun(ctx, "M", 6, input, nil, "codex", at); !errors.Is(e, store.ErrBudget) {
		t.Fatal("unknown cost not held", e)
	}
}

func TestEconomicEvidence(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	readyMission(t, db, "M")
	spec := store.NativeReservation{Operation: "one", Model: "haiku", Assignment: "release", Limit: 100, Reserve: 80}
	manifest := store.ContextManifest{Scope: "project", Format: "toon", Model: "haiku", Revision: 2}
	_, a, _, e := db.BeginHostRun(ctx, "M", 2, store.HostWorkspace{Root: "/work", Digest: "before", Native: &spec, Context: &manifest}, nil, "claude-code", at)
	if e != nil {
		t.Fatal(e)
	}
	if e = db.RecordNativeSession(ctx, "M", a.RunID, "session"); e != nil {
		t.Fatal(e)
	}
	cost := int64(42)
	_, _, _, e = db.FinishRun(ctx, "M", a.RunID, store.RunResult{Outcome: store.RunExited, Native: &store.NativeResult{Cost: &cost, Artifact: "after"}}, at)
	if e != nil {
		t.Fatal(e)
	}
	check := func(want bool) {
		t.Helper()
		rows, e := db.EconomicEvidence(ctx, "release", "haiku", "reported", store.EconomicContext{Scope: "project", Resume: false})
		if e != nil || len(rows) != 1 || rows[0].Verified != want || rows[0].Cost != cost || rows[0].Format != "toon" {
			t.Fatal(rows, e)
		}
	}
	turns, err := db.NativeTurns(ctx, "M")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SettleNative(ctx, "M", a.RunID, turns[0].Binding("M"), "sha256:"+strings.Repeat("a", 64), 53); err != nil {
		t.Fatal(err)
	}
	check(false)
	// Simulate a trusted verification event for a different artifact, then
	// a matching receipt and finally a failing re-verification.
	for i, v := range []struct {
		digest, decision string
		ok               bool
	}{{"other", "READY", false}, {"after", "READY", true}, {"after", "FAILED", false}} {
		e = inTx(ctx, db.db, func(tx *sql.Tx) error {
			ev := makeEvent("M", int64(i+7), "verification.completed", "", at, map[string]any{"receipt": map[string]any{"artifact": map[string]any{"digest": v.digest, "artifact_id": a.RunID}, "decision": v.decision}})
			ev.RunID = a.RunID
			ev.Attempt = a.Attempt
			return insertEvent(ctx, tx, ev)
		})
		if e != nil {
			t.Fatal(e)
		}
		check(v.ok)
		billed, err := db.EconomicEvidence(ctx, "release", "haiku", "billed-claude-code", store.EconomicContext{Scope: "project", Resume: false})
		if err != nil || len(billed) != 1 || billed[0].Cost != 53 || billed[0].Verified != v.ok {
			t.Fatal("billed projection", billed, err)
		}
		other, err := db.EconomicEvidence(ctx, "release", "haiku", "billed-codex", store.EconomicContext{Scope: "project", Resume: false})
		if err != nil || len(other) != 0 {
			t.Fatal("cross-provider billing", other, err)
		}
	}
	for _, x := range []struct {
		task, model, basis string
		resume             bool
	}{{"other", "haiku", "reported", false}, {"release", "haiku", "reported", true}, {"release", "other", "reported", false}, {"release", "haiku", "estimated", false}} {
		rows, e := db.EconomicEvidence(ctx, x.task, x.model, x.basis, store.EconomicContext{Scope: "project", Resume: x.resume})
		if e != nil || len(rows) != 0 {
			t.Fatal(rows, e)
		}
	}
}

func TestResumeRejectsRevokedMemory(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	readyMission(t, db, "M")
	n, e := db.PutNote(ctx, store.Note{Scope: "project", Mission: "M", ID: "config", Body: "version one"}, 0)
	if e != nil {
		t.Fatal(e)
	}
	spec := store.NativeReservation{Assignment: "edit", Model: "model", Limit: 100, Reserve: 10}
	w := store.HostWorkspace{Root: "/work", Digest: "before", Native: &spec, Context: &store.ContextManifest{Revision: 2, Model: "model", Format: "json", Scope: "project", Sources: []store.ContextSource{{Scope: n.Scope, ID: n.ID, Mission: n.Mission, Digest: n.Digest, Revision: n.Revision, SourceRevision: n.SourceRevision}}}}
	for i, op := range []string{"first", "second", "third"} {
		spec.Generation = i
		spec.Operation = op
		checkSamples := func(want int) {
			for _, resume := range []bool{false, true} {
				rows, err := db.EconomicEvidence(ctx, "edit", "model", "reported", store.EconomicContext{Scope: "project", Resume: resume})
				if err != nil || len(rows) != want {
					t.Fatalf("resume=%v want %d, got %+v %v", resume, want, rows, err)
				}
			}
		}
		if i == 2 {
			summary, err := db.SummarizeNative(ctx, "project", "version", "M")
			if err != nil || summary.Runs != 1 || summary.LatestRun != "M-run-1" || summary.Excerpts[0].Text != "version one" {
				t.Fatal(summary, err)
			}
			checkSamples(1)
			if e = db.ChangeNote(ctx, "project", "config", 1, "delete", ""); e != nil {
				t.Fatal(e)
			}
			summary, err = db.SummarizeNative(ctx, "project", "version", "M")
			if err != nil || summary.Runs != 0 {
				t.Fatal(summary, err)
			}
			checkSamples(0)
			w.Context = nil
		}
		_, a, _, e := db.BeginHostRun(ctx, "M", int64(2+2*i), w, nil, "claude-code", at)
		if i == 2 {
			if !errors.Is(e, store.ErrStaleRevision) {
				t.Fatal("resumed deleted source", e)
			}
			if countRows(t, db, "select count(*) from attempts") != 2 {
				t.Fatal("partial reservation")
			}
			return
		}
		if e != nil {
			t.Fatal(e)
		}
		if e = db.RecordNativeSession(ctx, "M", a.RunID, "session"); e != nil {
			t.Fatal(e)
		}
		cost := int64(5)
		if _, _, _, e = db.FinishRun(ctx, "M", a.RunID, store.RunResult{Outcome: store.RunExited, Native: &store.NativeResult{Cost: &cost, Artifact: "after"}}, at); e != nil {
			t.Fatal(e)
		}
		w.Context = &store.ContextManifest{Scope: "project", Revision: 4, Model: "model", Format: "json"}
		w.Digest = "after"
		spec.Session = "session"
	}
}

func TestSessionSearchCorrection(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	readyMission(t, db, "M")
	readyMission(t, db, "Origin")
	manifest := store.ContextManifest{Scope: "private", Revision: 2}
	var note store.Note
	for _, id := range []string{"routing", "limits"} {
		n, err := db.PutNote(ctx, store.Note{Scope: "private", ID: id, Body: "Résumé " + id, Mission: "Origin"}, 0)
		if err != nil {
			t.Fatal(err)
		}
		manifest.Sources = append(manifest.Sources, store.ContextSource{Scope: n.Scope, ID: n.ID, Mission: n.Mission, Revision: n.Revision, SourceRevision: n.SourceRevision, Digest: n.Digest})
		note = n
	}
	_, a, _, err := db.BeginHostRun(ctx, "M", 2, store.HostWorkspace{Root: "/work", Context: &manifest}, nil, "codex", at)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = db.FinishRun(ctx, "M", a.RunID, store.RunResult{Outcome: store.RunExited}, at); err != nil {
		t.Fatal(err)
	}
	if err = db.ChangeNote(ctx, "private", note.ID, 1, "share", note.Digest); err != nil {
		t.Fatal(err)
	}
	check := func(scope, query, mission string, want int) {
		t.Helper()
		matches, err := db.SearchSessions(ctx, scope, query, mission)
		if err != nil || len(matches) != want {
			t.Fatalf("%s %q %s got %+v %v", scope, query, mission, matches, err)
		}
	}
	check("shared", "limits", "", 0)
	check("private", "RÉSUMÉ routing", "Origin", 0)
	check("private", "RÉSUMÉ routing", "M", 1)
	check("private", "RÉSUMÉ", "", 2)
	summary, err := db.SummarizeNative(ctx, "private", "résumé", "M")
	if err != nil || summary.Runs != 0 {
		t.Fatal("included independent attempt", summary, err)
	}
	note.Body = "corrected limits"
	if _, err = db.PutNote(ctx, note, note.Revision); err != nil {
		t.Fatal(err)
	}
	// The first note still matches, but the launch also used a corrected source.
	check("private", "routing", "", 0)
	check("private", "corrected", "", 0)
}

func TestManagedReconcileRequiresDeadWorker(t *testing.T) {
	db, path := openTemp(t)
	ctx := context.Background()
	readyMission(t, db, "M")
	spec := store.NativeReservation{Operation: "one", Model: "haiku", Assignment: "edit", Limit: 100, Reserve: 60}
	_, a, _, err := db.BeginHostRun(ctx, "M", 2, store.HostWorkspace{Root: "/work", Digest: "before", Native: &spec}, nil, "claude-code", at)
	if err != nil {
		t.Fatal(err)
	}
	refuse := func(state store.Liveness, want error) {
		t.Helper()
		_, _, _, err := db.ReconcileAttempt(ctx, "M", 1, at, func(int, string) store.Liveness { return state }, true)
		if !errors.Is(err, want) {
			t.Fatalf("worker %s: want %v, got %v", state, want, err)
		}
	}
	refuse(store.LivenessUnknown, store.ErrAttemptUnverifiable)
	if err := db.RecordProcess(ctx, "M", a.RunID, 42, "boot:10"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	refuse(store.LivenessAlive, store.ErrAttemptAlive)
	refuse(store.LivenessUnknown, store.ErrAttemptUnverifiable)
	dead := func(pid int, identity string) store.Liveness {
		if pid != 42 || identity != "boot:10" {
			t.Fatal(pid, identity)
		}
		return store.LivenessDead
	}
	if _, _, _, err = db.ReconcileAttempt(ctx, "M", 1, at, dead, false); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = db.ReconcileAttempt(ctx, "M", 1, at, dead, false); !errors.Is(err, store.ErrAttemptNotActive) {
		t.Fatal(err)
	}
	turns, err := db.NativeTurns(ctx, "M")
	if err != nil || len(turns) != 1 || turns[0].Cost != nil || turns[0].Reserve != 60 || turns[0].Outcome != string(store.RunLost) {
		t.Fatal(turns, err)
	}
	if countRows(t, db, "select count(*) from events where type='run.reconciled'") != 1 {
		t.Fatal("duplicate or missing terminal event")
	}
}

func TestReconcileBeforeRegistration(t *testing.T) {
	db, path := openTemp(t)
	ctx := context.Background()
	readyMission(t, db, "M")
	spec := store.NativeReservation{Operation: "gated", Model: "model", Assignment: "edit", Limit: 100, Reserve: 60, GatePID: 812, GateIdentity: "boot:7"}
	_, a, _, err := db.BeginHostRun(ctx, "M", 2, store.HostWorkspace{Root: "/work", Digest: "before", Native: &spec}, nil, "codex", at)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	status := store.LivenessAlive
	check := func(pid int, id string) store.Liveness {
		if pid != 812 || id != "boot:7" {
			t.Fatal(pid, id)
		}
		return status
	}
	for _, force := range []bool{true, false} {
		status = store.LivenessAlive
		if _, _, _, err := db.ReconcileAttempt(ctx, "M", 1, at, check, force); !errors.Is(err, store.ErrAttemptAlive) {
			t.Fatal(err)
		}
		status = store.LivenessUnknown
		if _, _, _, err := db.ReconcileAttempt(ctx, "M", 1, at, check, force); !errors.Is(err, store.ErrAttemptUnverifiable) {
			t.Fatal(err)
		}
	}
	status = store.LivenessDead
	_, _, event, err := db.ReconcileAttempt(ctx, "M", 1, at, check, false)
	if err != nil || event.Payload["dispatch"] != "not_started" {
		t.Fatal(event, err)
	}
	turns, err := db.NativeTurns(ctx, "M")
	if err != nil || len(turns) != 1 || turns[0].Cost == nil || *turns[0].Cost != 0 {
		t.Fatal(turns, err)
	}
	if err := db.RecordProcess(ctx, "M", a.RunID, 813, "boot:8"); !errors.Is(err, store.ErrAttemptNotActive) {
		t.Fatal(err)
	}
}

func TestSessionSummaryBeyondSearchPage(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	readyMission(t, db, "M")
	readyMission(t, db, "Origin")
	manifest := store.ContextManifest{Scope: "private", Revision: 2}
	for i := 0; i < 105; i++ {
		n, err := db.PutNote(ctx, store.Note{Scope: "private", ID: fmt.Sprintf("n%d", i), Body: fmt.Sprintf("Résumé %d ", i%10) + strings.Repeat("界", 150), Mission: "Origin"}, 0)
		if err != nil {
			t.Fatal(err)
		}
		manifest.Sources = append(manifest.Sources, store.ContextSource{Scope: n.Scope, ID: n.ID, Mission: n.Mission, Revision: n.Revision, SourceRevision: n.SourceRevision, Digest: n.Digest})
	}
	_, a, _, err := db.BeginHostRun(ctx, "M", 2, store.HostWorkspace{Root: "/work", Context: &manifest}, nil, "codex", at)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = db.FinishRun(ctx, "M", a.RunID, store.RunResult{Outcome: store.RunExited}, at); err != nil {
		t.Fatal(err)
	}
	read := func(scope string) store.SessionSummary {
		t.Helper()
		s, err := db.SummarizeSessions(ctx, scope, "résumé", "M")
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := read("private")
	if s.MatchedPairs != 105 || s.Runs != 1 || s.Outcomes[string(store.RunExited)] != 1 || s.LatestRun != a.RunID || len(s.Excerpts) != 8 {
		t.Fatal(s)
	}
	for _, e := range s.Excerpts {
		if !utf8.ValidString(e.Text) || !e.Truncated || len(e.Text) > 256 || !strings.HasPrefix(e.Text, "Résumé") {
			t.Fatal(e)
		}
	}
	if read("shared").Runs != 0 || read("project").Runs != 0 {
		t.Fatal("scope leak")
	}
	if err := db.ChangeNote(ctx, "private", "n104", 1, "delete", ""); err != nil {
		t.Fatal(err)
	}
	if after := read("private"); after.Runs != 0 || len(after.Excerpts) != 0 {
		t.Fatal(after)
	}
}

func TestSessionSummaryFocus(t *testing.T) {
	text, cut := focusedExcerpt(strings.Repeat("界", 300)+"\nRésumé  relevant", []string{"résumé"})
	if !cut || !strings.Contains(text, "Résumé relevant") || len(text) > 256 || !utf8.ValidString(text) {
		t.Fatal(text)
	}
}

func TestResumeCannotRelabelMemory(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	readyMission(t, db, "M")
	n, err := db.PutNote(ctx, store.Note{Scope: "private", ID: "source", Mission: "M", Body: "private memory"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	manifest := store.ContextManifest{Scope: "private", Revision: 2, Sources: []store.ContextSource{{Scope: n.Scope, ID: n.ID, Mission: n.Mission, Revision: n.Revision, SourceRevision: n.SourceRevision, Digest: n.Digest}}}
	spec := store.NativeReservation{Operation: "first", Model: "haiku", Assignment: "edit", Limit: 100, Reserve: 20}
	w := store.HostWorkspace{Root: "/work", Digest: "before", Native: &spec, Context: &manifest}
	for i := 0; i < 2; i++ {
		_, a, _, err := db.BeginHostRun(ctx, "M", int64(2+i*2), w, nil, "claude-code", at)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.RecordNativeSession(ctx, "M", a.RunID, "s"); err != nil {
			t.Fatal(err)
		}
		amount := int64(1)
		if _, _, _, err := db.FinishRun(ctx, "M", a.RunID, store.RunResult{Outcome: store.RunExited, Native: &store.NativeResult{Cost: &amount, Artifact: "after"}}, at); err != nil {
			t.Fatal(err)
		}
		spec.Generation++
		spec.Operation = fmt.Sprintf("next-%d", i)
		spec.Session = "s"
		w.Digest = "after"
		w.Context = nil // an intervening raw prompt must not erase the inherited scope
	}
	for _, scope := range []string{"shared", "project"} {
		w.Context = &store.ContextManifest{Scope: scope, Revision: 6}
		if _, _, _, err := db.BeginHostRun(ctx, "M", 6, w, nil, "claude-code", at); !errors.Is(err, store.ErrStaleRevision) {
			t.Fatal("relabelled session", scope, err)
		}
	}
	if countRows(t, db, "select count(*) from native_turns") != 2 {
		t.Fatal("scope failure reserved a turn")
	}
	// Reconstruct a pre-fix second launch on this disposable DB. Its own
	// project note is valid. Only the inherited scope should exclude it.
	readyMission(t, db, "Origin")
	pub, err := db.PutNote(ctx, store.Note{Scope: "project", ID: "public", Mission: "Origin", Body: "routing"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	legacy := store.ContextManifest{Scope: "project", Model: "haiku", Format: "json", Revision: 4, Sources: []store.ContextSource{{Scope: pub.Scope, ID: pub.ID, Mission: pub.Mission, Revision: pub.Revision, SourceRevision: pub.SourceRevision, Digest: pub.Digest}}}
	raw, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	const filter = " WHERE mission_id='M' AND attempt=2 AND type='run.started' AND source='controller'"
	if _, err = db.db.ExecContext(ctx, "UPDATE events SET payload_json=json_set(payload_json,'$.context',json(?))"+filter, string(raw)); err != nil {
		t.Fatal(err)
	}
	current, err := db.CurrentRunMemory(ctx, "M")
	if err != nil || len(current) != 2 || !current["M-run-1"] || current["M-run-2"] {
		t.Fatal(current, err)
	}
	summary, err := db.SummarizeNative(ctx, "project", "routing", "M")
	if err != nil || summary.Runs != 0 {
		t.Fatal(summary, err)
	}
	rows, err := db.EconomicEvidence(ctx, "edit", "haiku", "reported", store.EconomicContext{Scope: "project", Resume: true})
	if err != nil || len(rows) > 0 {
		t.Fatal(rows, err)
	}
	w.Context = nil
	if _, _, _, err := db.BeginHostRun(ctx, "M", 6, w, nil, "claude-code", at); !errors.Is(err, store.ErrStaleRevision) {
		t.Fatal("resumed mixed session", err)
	}
	if _, err = db.db.ExecContext(ctx, "UPDATE events SET payload_json=json_remove(payload_json,'$.context')"+filter); err != nil {
		t.Fatal(err)
	}
	w.Context = &store.ContextManifest{Scope: "private", Revision: 6}
	if _, _, _, err := db.BeginHostRun(ctx, "M", 6, w, nil, "claude-code", at); err != nil {
		t.Fatal(err)
	}
}
