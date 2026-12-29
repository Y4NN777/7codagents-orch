package cli

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"github.com/Y4NN777/7codagents-orch/internal/host"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSkillFeedback(t *testing.T)       { checkSkillFeedback(t, false) }
func TestRevokeSkillFeedback(t *testing.T) { checkSkillFeedback(t, true) }

func checkSkillFeedback(t *testing.T, revoke bool) {
	db := dbPath(t)
	src, ws := newSource(t), filepath.Join(t.TempDir(), "work")
	script := "test -f done\n"
	if err := os.WriteFile(filepath.Join(src, "test.sh"), []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	call := func(want int, args ...string) map[string]any {
		t.Helper()
		code, env := runDB(t, db, append([]string{"mission"}, args...)...)
		if code != want {
			t.Fatalf("%v: %d %+v", args, code, env.Error)
		}
		if want != 0 {
			return nil
		}
		return resultMap(t, env)
	}
	call(0, "create", "--id", "M", "--goal", "greet", "--criterion", "C:write marker", "--constraint", fmt.Sprintf("check:C:%x:test.sh", sha256.Sum256([]byte(script))), "--constraint", "skill:skill-greet:C")
	call(0, "transition", "--id", "M", "--to", "Ready")
	if revoke {
		readyCLI(t, db, "Origin")
		path := filepath.Join(t.TempDir(), "note")
		if err := os.WriteFile(path, []byte("greet users"), 0600); err != nil {
			t.Fatal(err)
		}
		if code, e := runDB(t, db, "knowledge", "put", "--scope", "project", "--id", "greet", "--mission", "Origin", "--expect", "0", "--file", path); code != 0 {
			t.Fatal(e.Error)
		}
	}
	for _, tc := range []struct{ root, want string }{{"", "not_requested"}, {t.TempDir(), "missing"}} {
		args := []string{"context", "--id", "M", "--scope", "project", "--query", "greet", "--format", "auto"}
		if tc.root != "" {
			args = append(args, "--skills", tc.root)
		}
		r := call(0, args...)
		reasons, ok := r["skill_discovery"].(map[string]any)
		if !ok || reasons["skill-greet"] != tc.want {
			t.Fatal("skill discovery", reasons, tc.want)
		}
	}
	root := skillFixture(t)
	m := call(0, "context", "--id", "M", "--scope", "project", "--query", "greet", "--format", "auto", "--skills", root, "--skill-reports")
	digest := m["inputs"].(map[string]any)["skill-greet"]
	app := newTestApp(&bytes.Buffer{}, &bytes.Buffer{})
	app.DBPath = db
	app.Codex = scriptedHost{name: "codex", events: func(spec host.LaunchSpec) []host.Event {
		if spec.Prompt != m["text"] {
			t.Fatal("wrong prompt")
		}
		marker := "orch-skills/v1 skill-greet@" + digest.(string) + "=used"
		if !strings.Contains(spec.Prompt, "orch-skills/v1") || !strings.Contains(spec.Prompt, digest.(string)) {
			t.Fatal("missing usage protocol")
		}
		observation := scriptEvent(spec, 2, "report", "run.output", host.PayloadPolicy{}.Sanitize(map[string]any{"stream": "assistant", "text": marker}))
		observation.Source = "host.codex"
		return []host.Event{
			scriptEvent(spec, 1, "one", "run.started", map[string]any{"session_id": "s"}),
			observation, scriptEvent(spec, 3, "two", "run.terminated", map[string]any{"outcome": "exited", "exit_code": 0, "session_id": "s"}),
		}
	}}
	if code, e := runApp(t, app, "mission", "run", "--id", "M", "--source", src, "--workspace", ws, "--host", "codex", "--timeout", "15s", "--native-opt-in", "--context-digest", m["digest"].(string), "--context-format", "auto", "--context-scope", "project", "--context-query", "greet", "--context-skills", root, "--context-skill-reports"); code != 0 {
		t.Fatal(code, e.Error)
	}
	report := func(status string) map[string]any {
		t.Helper()
		entries := call(0, "feedback", "--id", "M", "--draft")["skills"].([]any)
		if len(entries) != 1 {
			t.Fatal(entries)
		}
		entry := entries[0].(map[string]any)
		if entry["status"] != status || entry["instructions"] != digest || entry["discovery"] != "selected" {
			t.Fatal(entry)
		}
		ttl := call(0, "graph", "--id", "M", "--project", "P", "--format", "turtle")["turtle"].(string)
		if strings.Contains(ttl, "orch-skills/v1") || strings.Contains(ttl, "write marker") {
			t.Fatal("raw skill details in graph")
		}
		if status == "source_revoked" {
			if strings.Contains(ttl, "orch:SkillVersion") || strings.Contains(ttl, "orch:SkillObservation") || strings.Contains(ttl, "orch:SkillReport") {
				t.Fatal("revoked skill in graph")
			}
		} else {
			for _, want := range []string{"orch:SkillObservation", "orch:forSkill", "orch:SkillReport", "orch:reportedBy", "orch:status \"used\"", "orch:status \"" + status + "\""} {
				if !strings.Contains(ttl, want) {
					t.Fatalf("graph missing %s", want)
				}
			}
			expected := status == "verified" || status == "failed"
			if strings.Count(ttl, "orch:checkedBy") != map[bool]int{true: 1, false: 0}[expected] {
				t.Fatal("wrong evidence count", ttl)
			}
			if expected && !strings.Contains(ttl, "orch:checkedBy <urn:7codagents-orch:graph:P:M:Evidence:"+entry["receipt_id"].(string)+"%2FC>") {
				t.Fatal("wrong receipt", ttl)
			}
		}
		if status == "source_revoked" {
			if entry["reported_use"] != nil || entry["report_event"] != nil {
				t.Fatal(entry)
			}
		} else if entry["reported_use"] != "used" || entry["report_event"] == nil {
			t.Fatal("missing report", entry)
		}
		if status == "failed" {
			edit, ok := entry["draft"].(map[string]any)
			if !ok || edit["base"] != digest || edit["receipt_id"] != entry["receipt_id"] || !strings.Contains(edit["append"].(string), "write marker") || edit["path"] != "SKILL.md" {
				t.Fatal(entry)
			}
		} else if entry["draft"] != nil {
			t.Fatal("draft without live failure", entry)
		}
		return entry
	}
	report("loaded")
	call(ExitBlocked, "verify", "--id", "M", "--expect", "4")
	failed := report("failed")
	if call(0, "feedback", "--id", "M")["skills"].([]any)[0].(map[string]any)["draft"] != nil {
		t.Fatal("unexpected disclosure")
	}
	if failed["proposal"] == nil {
		t.Fatal("missing review proposal")
	}
	profile := t.TempDir()
	install := []string{"install", "--profile", profile, "--name", "greet", "--source", filepath.Join(root, "greet")}
	preview := resultMap(t, skillCall(t, 0, install...))
	skillCall(t, 0, append(install, "--approve", preview["approval"].(string))...)
	candidate := filepath.Join(skillFixture(t), "greet")
	base, err := os.ReadFile(filepath.Join(root, "greet", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	suite := filepath.Join(t.TempDir(), "suite.json")
	for path, body := range map[string]string{
		filepath.Join(candidate, "SKILL.md"):                 string(base) + failed["draft"].(map[string]any)["append"].(string),
		filepath.Join(candidate, "references", "sample.txt"): "done {{input}}",
		suite: `{"schema_version":"1","cases":[{"resource":"references/sample.txt","input":"Ada","expected":"done Ada"}]}`,
	} {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	improve := []string{"improve", "--id", "M", "--receipt", failed["receipt_id"].(string), "--profile", profile, "--name", "greet", "--source", candidate, "--suite", suite}
	proposal := call(0, improve...)
	if proposal["applied"] != false || proposal["instructions"] != digest || proposal["evidence"] != failed["receipt_id"] {
		t.Fatal(proposal)
	}
	apply := append(improve, "--approve", proposal["approval"].(string))
	if revoke {
		checkSessionHits(t, db, 1)
		if code, e := runDB(t, db, "knowledge", "delete", "--scope", "project", "--id", "greet", "--expect", "1"); code != 0 {
			t.Fatal(e.Error)
		}
		checkSessionHits(t, db, 0)
		call(ExitBlocked, apply...)
		entry := report("source_revoked")
		if entry["proposal"] != nil || entry["receipt_id"] != nil {
			t.Fatal(entry)
		}
		return
	}
	if applied := call(0, apply...); applied["applied"] != true {
		t.Fatal(applied)
	}
	call(ExitBlocked, improve...) // the active instructions no longer match the failed run
	restore := []string{"restore", "--profile", profile, "--name", "greet", "--digest", proposal["before"].(string)}
	token := resultMap(t, skillCall(t, 0, restore...))["approval"].(string)
	skillCall(t, 0, append(restore, "--approve", token)...)
	apply = append(improve, "--approve", call(0, improve...)["approval"].(string))
	if err := os.WriteFile(filepath.Join(ws, "done"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	checkSessionHits(t, db, 0)
	call(ExitBlocked, apply...)
	if report("stale")["proposal"] != nil {
		t.Fatal("obsolete suggestion")
	}
	call(0, "verify", "--id", "M", "--expect", "4")
	report("verified")
	call(ExitBlocked, improve...) // superseded receipt
}

func checkSessionHits(t *testing.T, db string, want int) {
	t.Helper()
	for _, scope := range []string{"project", "private", "shared"} {
		code, graph := runDB(t, db, "mission", "graph", "--id", "M", "--project", "P", "--scope", scope, "--query", "greet", "--from", "Run:M-run-1", "--depth", "1")
		if code != 0 {
			t.Fatal(graph.Error)
		}
		found := false
		for _, value := range resultMap(t, graph)["Edges"].([]any) {
			edge := value.(map[string]any)
			if edge["Relation"] == "uses" && strings.HasPrefix(edge["To"].(string), "Knowledge:project:greet:1@") {
				found = true
			}
		}
		if found != (scope == "project" && want == 1) {
			t.Fatalf("wrong knowledge edge %s found=%v", scope, found)
		}

		code, e := runDB(t, db, "knowledge", "sessions", "--scope", scope, "--query", "USERS greet")
		if code != 0 {
			t.Fatal(code, e.Error)
		}
		hits := resultMap(t, e)["matches"].([]any)
		count := 0
		if scope == "project" {
			count = want
		}
		code, summary := runDB(t, db, "knowledge", "summary", "--mission", "M", "--scope", scope, "--query", "USERS greet")
		if code != 0 {
			t.Fatal(code, summary.Error)
		}
		data := resultMap(t, summary)
		excerpts := data["untrusted_excerpts"].([]any)
		if data["runs"] != float64(count) || len(excerpts) != count {
			t.Fatal(data)
		}
		if count > 0 {
			item := excerpts[0].(map[string]any)
			if item["text"] != "greet users" || item["native_session_id"] != nil || item["prompt"] != nil {
				t.Fatal(item)
			}
		}
		if len(hits) != count {
			t.Fatal(scope, hits)
		}
		if count > 0 {
			hit := hits[0].(map[string]any)
			if hit["mission_id"] != "M" || hit["run_id"] != "M-run-1" || hit["note_id"] != "greet" || hit["body"] != nil || hit["native_session_id"] != nil {
				t.Fatal(hit)
			}
		}
	}
}
