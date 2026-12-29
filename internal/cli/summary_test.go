package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Y4NN777/7codagents-orch/internal/host"
)

func TestCompiledResumeSummary(t *testing.T) {
	db := dbPath(t)
	readyCLI(t, db, "M")
	readyCLI(t, db, "Origin")
	dir := t.TempDir()
	state := filepath.Join(dir, "state")
	if err := os.Mkdir(state, 0700); err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(dir, "key")
	if err := os.WriteFile(key, make([]byte, 32), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ORCH_RESTART_KEY", key)
	note := filepath.Join(dir, "note")
	if err := os.WriteFile(note, []byte("routing decision "+strings.Repeat("a", 2000)+" OMITTAIL"), 0600); err != nil {
		t.Fatal(err)
	}
	if code, e := runDB(t, db, "knowledge", "put", "--scope", "project", "--mission", "Origin", "--id", "route", "--file", note, "--expect", "0"); code != 0 {
		t.Fatal(e.Error)
	}
	preview := func(want int, format string, extra ...string) map[string]any {
		t.Helper()
		args := []string{"mission", "context", "--id", "M", "--scope", "project", "--query", "routing", "--format", format}
		code, e := runDB(t, db, append(args, extra...)...)
		if code != want {
			t.Fatal(code, e.Error)
		}
		if want != 0 {
			return nil
		}
		return resultMap(t, e)
	}
	first := preview(0, "json")
	expected := first["text"].(string)
	calls, resumes := 0, 0
	stub := resumeStub{scriptedHost{name: "claude-code", events: func(s host.LaunchSpec) []host.Event {
		calls++
		if s.Prompt != expected {
			t.Fatal("wrong prompt after reopen")
		}
		return []host.Event{scriptEvent(s, 1, "a", "run.started", nil), scriptEvent(s, 2, "b", "run.result", map[string]any{"total_cost_usd": 0.01}), scriptEvent(s, 3, "c", "run.terminated", map[string]any{"outcome": "exited", "result": "success", "session_id": "sess1", "exit_code": 0})}
	}}, &resumes}
	run := func(want int, r map[string]any, more ...string) {
		t.Helper()
		app := newTestApp(&bytes.Buffer{}, &bytes.Buffer{})
		app.Claude = stub
		app.DBPath = db
		args := []string{"mission", "run", "--id", "M", "--workspace", filepath.Join(dir, "work"), "--native-opt-in", "--host", "claude-code", "--timeout", "30s", "--checkpoint-dir", state, "--native-model", "haiku", "--budget-nusd", "200000000", "--reserve-nusd", "100000000", "--context-digest", r["digest"].(string), "--context-query", "routing", "--context-scope", "project", "--context-format", r["format"].(string)}
		code, e := runApp(t, app, append(args, more...)...)
		if code != want {
			t.Fatal(code, e.Error)
		}
	}
	run(0, first, "--source", newSource(t))
	for _, format := range []string{"markdown", "json", "toon"} {
		r := preview(0, format, "--session-summary")
		text := r["text"].(string)
		unabridged := preview(0, format)["text"].(string)
		if len(text) >= len(unabridged) {
			t.Fatalf("no reduction for %s", format)
		}
		t.Logf("%s %d -> %d bytes", format, len(unabridged), len(text))
		if !strings.Contains(text, "routing decision") || strings.Contains(text, "OMITTAIL") || !strings.Contains(text, "M-run-1") || strings.Contains(text, "sess1") || r["inputs"].(map[string]any)["session-summary"] == nil {
			t.Fatal(text)
		}
	}
	preview(ExitBlocked, "json", "--session-summary", "--max-bytes", "180")
	for _, history := range []string{"sqlite:start", "sqlite:resume"} {
		want := 0
		if history == "sqlite:start" {
			want = ExitBlocked
		}
		preview(want, "auto", "--session-summary", "--history", history, "--model", "claude-haiku-4-5-20251001", "--window", "64000", "--workload", "edit", "--cost-basis", "reported")
	}
	full := preview(0, "json", "--session-summary", "--require-note", "route")
	if !strings.Contains(full["text"].(string), "OMITTAIL") {
		t.Fatal("required note shortened")
	}
	r := preview(0, "json", "--session-summary")
	expected = r["text"].(string)
	run(ExitBlocked, r, "--source", newSource(t), "--context-session-summary")
	run(0, r, "--resume-from", "M-run-1", "--context-session-summary")
	next := preview(0, "json", "--session-summary")
	if code, e := runDB(t, db, "knowledge", "delete", "--scope", "project", "--id", "route", "--expect", "1"); code != 0 {
		t.Fatal(e.Error)
	}
	run(ExitBlocked, next, "--resume-from", "M-run-2", "--context-session-summary")
	if calls != 2 || resumes != 1 {
		t.Fatal(calls, resumes)
	}
}
