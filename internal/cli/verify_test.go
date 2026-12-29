package cli

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestVerifiedApproval(t *testing.T) {
	for _, scenario := range []string{"manual", "pass", "missing", "changed", "stale", "failed", "modified check", "unknown receipt", "skipped", "superseded", "mutating", "local"} {
		t.Run(scenario, func(t *testing.T) {
			db := dbPath(t)
			src := newSource(t)
			script := "test \"$(cat input.txt)\" = hello\n"
			if scenario == "failed" {
				script = "exit 1\n"
			}
			if scenario == "mutating" {
				script = "touch change\n"
			}
			if scenario == "skipped" {
				script = "exit 77\n"
			}
			write := func(path, value string) {
				t.Helper()
				if err := os.WriteFile(path, []byte(value), 0600); err != nil {
					t.Fatal(err)
				}
			}
			write(filepath.Join(src, "test.sh"), script)
			ws := filepath.Join(t.TempDir(), "work")
			call := func(want int, args ...string) Envelope {
				t.Helper()
				code, env := runDB(t, db, append([]string{"mission"}, args...)...)
				if code != want {
					t.Fatalf("%v: got %d want %d: %+v", args, code, want, env)
				}
				return env
			}
			call(0, "create", "--id", "M", "--goal", "greet", "--criterion", "C:input is hello", "--constraint", fmt.Sprintf("check:C:%x:test.sh", sha256.Sum256([]byte(script))))
			call(0, "transition", "--id", "M", "--to", "Ready")
			if scenario == "local" {
				call(0, "run", "--id", "M", "--source", src, "--workspace", ws, "--", "/bin/sh", "-c", "touch worker-output")
			} else {
				call(0, "run", "--id", "M", "--source", src, "--workspace", ws, "--host", "fake")
			}
			if scenario == "manual" {
				call(ExitBlocked, "transition", "--id", "M", "--to", "Succeeded", "--expect", "4")
				return
			}
			want := 0
			switch scenario {
			case "missing":
				if err := os.Remove(filepath.Join(ws, "test.sh")); err != nil {
					t.Fatal(err)
				}
				want = ExitBlocked
			case "modified check":
				write(filepath.Join(ws, "test.sh"), "exit 0\n")
				want = ExitBlocked
			case "failed", "skipped", "mutating":
				want = ExitBlocked
			}
			call(want, "verify", "--id", "M", "--expect", "4")
			journal := resultMap(t, call(0, "events", "--id", "M"))["events"].([]any)
			last := journal[len(journal)-1].(map[string]any)
			if last["type"] != "verification.completed" {
				t.Fatal(last)
			}
			receipt := last["payload"].(map[string]any)["receipt"].(map[string]any)
			id := receipt["receipt_id"].(string)
			if scenario == "local" && receipt["artifact"].(map[string]any)["dirty"] != true {
				t.Fatal("worker change missing from receipt")
			}
			if scenario == "superseded" {
				call(0, "verify", "--id", "M", "--expect", "4")
				want = ExitBlocked
			}
			status := receipt["criteria"].([]any)[0].(map[string]any)["status"]
			switch scenario {
			case "missing", "modified check":
				if status != "unknown" {
					t.Fatal(status)
				}
			case "failed", "mutating":
				if status != "failed" {
					t.Fatal(status)
				}
			case "skipped":
				if status != "skipped" {
					t.Fatal(status)
				}
			default:
				if status != "passed" {
					t.Fatal(status)
				}
			}
			rev := "4"
			if scenario == "changed" {
				write(filepath.Join(ws, "other.txt"), "new")
				want = ExitBlocked
			}
			if scenario == "stale" {
				rev = "3"
				want = ExitInconsistent
			}
			if scenario == "unknown receipt" {
				id = "other"
				want = ExitBlocked
			}
			call(want, "approve", "--id", "M", "--expect", rev, "--receipt", id)
			state := resultMap(t, call(0, "show", "--id", "M"))["state"]
			if want == 0 && state != "Succeeded" || want != 0 && state != "Verifying" {
				t.Fatalf("state %v", state)
			}
		})
	}
}

func TestReadiness(t *testing.T) {
	db, src, ws := dbPath(t), newSource(t), filepath.Join(t.TempDir(), "ws")
	script := "test -f input.txt"
	if err := os.WriteFile(filepath.Join(src, "test.sh"), []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	call := func(want int, args ...string) Envelope {
		t.Helper()
		code, e := runDB(t, db, append([]string{"mission"}, args...)...)
		if code != want {
			t.Fatal(args, code, e.Error)
		}
		return e
	}
	call(0, "create", "--id", "M", "--goal", "readiness", "--criterion", "C:input", "--constraint", fmt.Sprintf("check:C:%x:test.sh", sha256.Sum256([]byte(script))))
	call(0, "transition", "--id", "M", "--to", "Ready")
	call(0, "run", "--host", "fake", "--id", "M", "--source", src, "--workspace", ws)
	receipt := resultMap(t, call(0, "verify", "--id", "M", "--expect", "4"))
	args := []string{"readiness", "--id", "M", "--expect", "4", "--receipt", receipt["receipt_id"].(string)}
	events := func() int { return len(resultMap(t, call(0, "events", "--id", "M"))["events"].([]any)) }
	n := events()
	if resultMap(t, call(0, args...))["receipt_id"] != receipt["receipt_id"] || events() != n {
		t.Fatal("unexpected readiness state change")
	}
	args[4] = "3"
	call(ExitInconsistent, args...)
	args[4] = "4"
	if err := os.WriteFile(filepath.Join(ws, "input.txt"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	call(ExitBlocked, args...)
	args[0] = "approve"
	call(ExitBlocked, args...)
	if events() != n {
		t.Fatal("failed review edited history")
	}
}
