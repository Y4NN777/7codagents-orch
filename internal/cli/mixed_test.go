package cli

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestMixedMission(t *testing.T) {
	src := newSource(t)
	script := "printf 'HELLO\\n' | cmp - output.txt\n"
	if err := os.WriteFile(filepath.Join(src, "test.sh"), []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	rules := `{"actor":"controller","action":"delegate","resource":"fixture.uppercase","effect":"allow"},{"actor":"controller","action":"invoke","resource":"file.digest","effect":"allow"}`
	for _, resource := range []string{"mixed", "local"} {
		for _, action := range []string{"launch", "verify", "approve"} {
			rules += fmt.Sprintf(`,{"actor":"operator","action":%q,"resource":%q,"effect":"allow"}`, action, resource)
		}
	}
	for _, arm := range []string{"mixed", "local"} {
		t.Run(arm, func(t *testing.T) {
			db, root := dbPath(t), t.TempDir()
			governed(t, db, root, rules, "--constraint", fmt.Sprintf("check:C:%x:test.sh", sha256.Sum256([]byte(script))))
			call := func(args ...string) map[string]any {
				t.Helper()
				code, e := runDB(t, db, append([]string{"mission"}, args...)...)
				if code != 0 {
					t.Fatal(args, code, e.Error)
				}
				return resultMap(t, e)
			}
			args := []string{"run", "--id", "M-001", "--host", arm, "--source", src, "--workspace", filepath.Join(root, "work"), "--timeout", "5s"}
			if arm == "mixed" {
				args = append(args, "--assignment", "child")
			} else {
				args = append(args, "--", "/bin/sh", "-c", "LC_ALL=C tr a-z A-Z < input.txt > output.txt")
			}
			call(args...)
			events := call("events", "--id", "M-001")["events"].([]any)
			var modes string
			for _, raw := range events {
				ev := raw.(map[string]any)
				if ev["type"] == "operation.completed" {
					payload := ev["payload"].(map[string]any)
					modes += payload["mode"].(string)
					if payload["digest"] != fmt.Sprintf("sha256:%x", sha256.Sum256([]byte("HELLO\n"))) {
						t.Fatal(payload)
					}
				}
			}
			if (arm == "mixed" && modes != "AB") || (arm == "local" && modes != "") {
				t.Fatal(modes)
			}
			receipt := call("verify", "--id", "M-001", "--expect", "4")
			call("approve", "--id", "M-001", "--expect", "4", "--receipt", receipt["receipt_id"].(string))
		})
	}
}
