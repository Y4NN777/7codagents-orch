package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

func TestMissionRunLocalIsolationFailsClosed(t *testing.T) {
	db := dbPath(t)
	readyCLI(t, db, "M-ISO")
	src := newSource(t)
	ws := filepath.Join(t.TempDir(), "workspace")
	sh := requireSh(t)
	t.Setenv("ORCH_ISOLATION", filepath.Join(t.TempDir(), "missing-boundary"))

	code, env := runDB(t, db, "mission", "run", "--id", "M-ISO", "--source", src, "--workspace", ws,
		"--host", "local", "--isolate", "--", sh, "-c", "true")
	if code != ExitUnsupported || env.OK || env.Error == nil || env.Error.Kind != "unsupported" {
		t.Fatalf("run: exit = %d env = %+v", code, env)
	}
	if !strings.Contains(env.Error.Message, "local isolation unavailable") ||
		!strings.Contains(env.Error.Message, "isolation boundary unavailable") {
		t.Fatalf("error = %q", env.Error.Message)
	}
	if _, err := os.Stat(ws); !os.IsNotExist(err) {
		t.Fatalf("refused isolated run created workspace: %v", err)
	}
	code, env = runDB(t, db, "mission", "show", "--id", "M-ISO")
	if code != ExitOK || resultMap(t, env)["state"] != "Ready" || resultMap(t, env)["revision"] != float64(2) {
		t.Fatalf("mission changed: %+v", env)
	}
	code, env = runDB(t, db, "mission", "events", "--id", "M-ISO")
	if code != ExitOK {
		t.Fatal("events failed")
	}
	if events := resultMap(t, env)["events"].([]any); len(events) != 2 {
		t.Fatalf("refused isolated run wrote events: %d", len(events))
	}
}

func TestMissionRunLocalIsolationWrapsWorker(t *testing.T) {
	db := dbPath(t)
	readyCLI(t, db, "M-ISO")
	src := newSource(t)
	ws := filepath.Join(t.TempDir(), "workspace")
	sh := requireSh(t)
	logPath := filepath.Join(t.TempDir(), "boundary.args")
	boundary := filepath.Join(t.TempDir(), "boundary-stub")
	script := "#!/bin/sh\n" +
		"printf '%s\\n' \"$@\" > " + shellSingleQuote(logPath) + "\n" +
		"while [ \"$#\" -gt 0 ] && [ \"$1\" != \"--\" ]; do shift; done\n" +
		"if [ \"$#\" -gt 0 ]; then shift; fi\n" +
		"exec \"$@\"\n"
	if err := os.WriteFile(boundary, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ORCH_ISOLATION", boundary)

	worker := "printf 'isolated-out\\n'; pwd"
	code, env := runDB(t, db, "mission", "run", "--id", "M-ISO", "--source", src, "--workspace", ws,
		"--host", "local", "--isolate", "--timeout", "10s", "--", sh, "-c", worker)
	if code != ExitOK || !env.OK {
		t.Fatalf("run: exit = %d env = %+v", code, env)
	}
	res := resultMap(t, env)
	if res["outcome"] != "exited" || res["mission"].(map[string]any)["state"] != "Verifying" {
		t.Fatalf("result = %+v", res)
	}
	att := res["attempt"].(map[string]any)
	rawArgv := att["argv"].([]any)
	argv := make([]string, len(rawArgv))
	for i, value := range rawArgv {
		argv[i] = value.(string)
	}
	if len(argv) == 0 || argv[0] != boundary {
		t.Fatalf("attempt argv = %q, want boundary %q first", argv, boundary)
	}
	wantTail := []string{
		"--die-with-parent", "--unshare-pid", "--unshare-ipc", "--unshare-uts",
		"--ro-bind", "/", "/", "--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp",
		"--bind", ws, ws, "--chdir", ws, "--", sh, "-c", worker,
	}
	if !reflect.DeepEqual(argv[1:], wantTail) {
		t.Fatalf("boundary argv = %q, want %q", argv[1:], wantTail)
	}
	recorded, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(recorded) != strings.Join(wantTail, "\n")+"\n" {
		t.Fatalf("boundary log = %q", recorded)
	}
	stdout, err := os.ReadFile(filepath.Join(ws, ".orch", "stdout.log"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(stdout)) != "isolated-out\n"+ws {
		t.Fatalf("stdout = %q, want worker output and workspace pwd", stdout)
	}
	if att["pid_start"] == nil || att["ended_at"] == nil {
		t.Fatalf("attempt = %+v", att)
	}
}
