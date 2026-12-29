package cli

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Y4NN777/7codagents-orch/internal/host/claude"
	"github.com/Y4NN777/7codagents-orch/internal/host/codex"
)

// Real host parsers and isolation, disposable local protocol producers.
// The same independent check passes regardless of the reported use.
func TestSkillReportAdapters(t *testing.T) {
	if os.Getenv("ORCH_VERIFY_ISOLATION") != "1" {
		t.Skip("requires Bubblewrap and executable /var/tmp")
	}
	// The worker sees a fresh /tmp. Keep only the fixed executables outside it.
	dir, err := os.MkdirTemp("/var/tmp", "orch-skill-stubs-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Remove(dir); err != nil {
			t.Error(err)
		}
	})
	for _, name := range []string{"claude-code", "codex"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(skillAdapterStub), 0700); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.Remove(path); err != nil {
				t.Error(err)
			}
		})
		for _, format := range []string{"markdown", "json", "toon"} {
			t.Run(name+"/"+format, func(t *testing.T) {
				db, src, root := dbPath(t), newSource(t), skillFixture(t)
				ws := filepath.Join(t.TempDir(), "workspace")
				check := []byte("test -f done\n")
				if err := os.WriteFile(filepath.Join(src, "check.sh"), check, 0600); err != nil {
					t.Fatal(err)
				}
				call := func(args ...string) map[string]any {
					t.Helper()
					code, env := runDB(t, db, append([]string{"mission"}, args...)...)
					if code != 0 {
						t.Fatal(code, env.Error)
					}
					return resultMap(t, env)
				}
				call("create", "--id", "M", "--goal", "greet", "--criterion", "C:marker", "--constraint", fmt.Sprintf("check:C:%x:check.sh", sha256.Sum256(check)), "--constraint", "skill:skill-greet:C")
				call("transition", "--id", "M", "--to", "Ready")
				preview := call("context", "--id", "M", "--scope", "project", "--query", "greet", "--format", format, "--skills", root, "--skill-reports")
				app := newTestApp(&bytes.Buffer{}, &bytes.Buffer{})
				app.DBPath = db
				want := "used"
				if name == "codex" {
					app.Codex = codex.New(codex.Options{Path: path})
				} else {
					app.Claude = claude.New(claude.Options{Path: path})
					want = "skipped"
				}
				if code, env := runApp(t, app, "mission", "run", "--id", "M", "--source", src, "--workspace", ws, "--host", name, "--native-opt-in", "--timeout", "30s", "--context-digest", preview["digest"].(string), "--context-query", "greet", "--context-scope", "project", "--context-format", format, "--context-skills", root, "--context-skill-reports"); code != 0 {
					t.Fatal(code, env.Error)
				}
				call("verify", "--id", "M", "--expect", "4")
				f := call("feedback", "--id", "M")["skills"].([]any)[0].(map[string]any)
				if f["reported_use"] != want || f["status"] != "verified" || f["report_event"] == nil {
					t.Fatal(f)
				}
				rdf := call("graph", "--id", "M", "--project", "P", "--format", "turtle")["turtle"].(string)
				if !strings.Contains(rdf, "orch:checkedBy") || !strings.Contains(rdf, "orch:SkillReport") || strings.Contains(rdf, "orch-skills/v1") {
					t.Fatal("missing or raw report")
				}
			})
		}
	}
}

const skillAdapterStub = `#!/bin/bash
set -eu
if [[ $1 == --version ]];then echo stub;exit;fi
input=$(cat)
marker=$(grep -oE 'orch-skills/v1 skill-greet@sha256:[0-9a-f]{64}=\?' <<<"$input")
test -n "$marker"
echo done >done
if [[ $0 == */codex ]];then
echo '{"type":"thread.started","thread_id":"thread-stub-1"}'
echo '{"type":"turn.started"}'
printf '{"type":"item.completed","item":{"id":"one","type":"agent_message","text":"%s=used"}}\n' "${marker%=*}"
echo '{"type":"turn.completed","usage":{"input_tokens":10,"output_tokens":2}}'
else
echo '{"type":"system","subtype":"init","session_id":"sess-stub-1","model":"claude-stub","cwd":"/work"}'
printf '{"type":"assistant","message":{"content":[{"type":"text","text":"%s=skipped"}]}}\n' "${marker%=*}"
echo '{"type":"result","subtype":"success","is_error":false,"result":"done","session_id":"sess-stub-1","total_cost_usd":0}'
fi
`
