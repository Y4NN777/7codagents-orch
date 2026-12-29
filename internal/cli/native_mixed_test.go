package cli

import (
	"bytes"
	"github.com/Y4NN777/7codagents-orch/internal/host"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNativeMixed(t *testing.T) {
	for _, mode := range []string{"allow", "deny", "missing"} {
		t.Run(mode, func(t *testing.T) {
			root, db, src := t.TempDir(), dbPath(t), newSource(t)
			path := filepath.Join(root, "policy")
			rules := `{"version":1,"max_attempts":1,"timeout_seconds":60,"allow_unknown_cost":true,"workspace_root":"` + root + `","rules":[{"actor":"operator","action":"launch","resource":"codex","effect":"allow"},{"actor":"controller","action":"delegate","resource":"codex","effect":"allow"},{"actor":"controller","action":"invoke","resource":"file.digest","effect":"` + map[bool]string{true: "deny", false: "allow"}[mode == "deny"] + `"}]}`
			if err := os.WriteFile(path, []byte(rules), 0600); err != nil {
				t.Fatal(err)
			}
			if c, e := runDB(t, db, "mission", "create", "--id", "M", "--goal", "edit", "--criterion", "C:edit", "--policy", path); c != 0 {
				t.Fatal(e.Error)
			}
			if c, e := runDB(t, db, "mission", "transition", "--id", "M", "--to", "Ready"); c != 0 {
				t.Fatal(e.Error)
			}
			app := newTestApp(&bytes.Buffer{}, &bytes.Buffer{})
			app.DBPath = db
			called := false
			app.Codex = scriptedHost{name: "codex", events: func(s host.LaunchSpec) []host.Event {
				called = true
				return []host.Event{scriptEvent(s, 1, "start", "run.started", nil), scriptEvent(s, 2, "end", "run.terminated", map[string]any{"outcome": "exited", "exit_code": 0, "result": "success"})}
			}}
			file := "input.txt"
			if mode == "missing" {
				file = "missing"
			}
			code, e := runApp(t, app, "mission", "run", "--id", "M", "--source", src, "--workspace", filepath.Join(root, "ws"), "--native-opt-in", "--timeout", "30s", "--host", "codex", "--prompt", "test", "--digest-file", file)
			if code != map[string]int{"allow": 0, "deny": ExitBlocked, "missing": ExitFailed}[mode] || called != (mode != "deny") {
				t.Fatal(code, e.Error, called)
			}
			if mode == "allow" {
				_, journal := runDB(t, db, "mission", "events", "--id", "M")
				var seen []string
				for _, raw := range resultMap(t, journal)["events"].([]any) {
					event := raw.(map[string]any)
					if event["type"] == "operation.completed" {
						seen = append(seen, event["payload"].(map[string]any)["mode"].(string))
					}
				}
				if strings.Join(seen, "") != "AB" {
					t.Fatal(seen)
				}
			}
		})
	}
}
