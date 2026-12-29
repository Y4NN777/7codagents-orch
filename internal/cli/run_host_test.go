package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/host"
)

func runApp(t *testing.T, app *App, args ...string) (int, Envelope) {
	t.Helper()
	var stdout bytes.Buffer
	app.Stdout = &stdout
	code := app.Run(append([]string{"--json"}, args...))
	var env Envelope
	if stdout.Len() > 0 {
		if err := json.Unmarshal(stdout.Bytes(), &env); err != nil {
			t.Fatalf("stdout is not one JSON envelope: %v\n%s", err, stdout.String())
		}
	}
	return code, env
}

func TestMissionRunFakeHostSuccessPersistsObservations(t *testing.T) {
	db := dbPath(t)
	readyCLI(t, db, "M-HOST")
	src := newSource(t)
	ws := filepath.Join(t.TempDir(), "workspace")

	code, env := runDB(t, db, "mission", "run", "--id", "M-HOST", "--source", src, "--workspace", ws,
		"--host", "fake", "--scenario", "success", "--assignment", "A-7")
	if code != ExitOK || !env.OK {
		t.Fatalf("run: exit = %d, env = %+v", code, env)
	}
	res := resultMap(t, env)
	if res["outcome"] != "exited" || res["host"] != "fake" || res["assignment"] != "A-7" ||
		res["scenario"] != "success" || res["observations"] != float64(1) {
		t.Fatalf("result = %+v", res)
	}
	m := res["mission"].(map[string]any)
	if m["state"] != "Verifying" || m["revision"] != float64(4) {
		t.Fatalf("mission = %+v", m)
	}
	att := res["attempt"].(map[string]any)
	if att["host"] != "fake" || att["run_id"] != "M-HOST-run-1" || att["attempt"] != float64(1) || att["outcome"] != "exited" {
		t.Fatalf("attempt = %+v", att)
	}
	ev := res["event"].(map[string]any)
	payload := ev["payload"].(map[string]any)
	if ev["type"] != "run.terminated" || payload["host"] != "fake" || payload["outcome"] != "exited" ||
		payload["host_outcome"] != "exited" || payload["exit_code"] != float64(0) {
		t.Fatalf("terminated event = %+v", ev)
	}
	if _, err := os.Stat(filepath.Join(ws, ".orch-workspace")); err != nil {
		t.Fatalf("workspace marker missing: %v", err)
	}

	// The event journal contains controller run.started once, one persisted
	// host observation, one controller transition and one final terminal event.
	code, env = runDB(t, db, "mission", "events", "--id", "M-HOST")
	if code != ExitOK {
		t.Fatalf("events exit = %d", code)
	}
	events := resultMap(t, env)["events"].([]any)
	wantTypes := []string{
		"mission.created", "mission.transitioned", "mission.transitioned",
		"run.started", "run.output", "mission.transitioned", "run.terminated",
	}
	if len(events) != len(wantTypes) {
		t.Fatalf("events = %d, want %d: %+v", len(events), len(wantTypes), events)
	}
	for i, want := range wantTypes {
		got := events[i].(map[string]any)
		if got["type"] != want {
			t.Fatalf("event %d type = %v, want %s", i, got["type"], want)
		}
	}
	started := events[3].(map[string]any)
	if started["payload"].(map[string]any)["host"] != "fake" || started["run_id"] != "M-HOST-run-1" {
		t.Fatalf("run.started = %+v", started)
	}
	obs := events[4].(map[string]any)
	if obs["source"] != "host.fake" || obs["run_id"] != "M-HOST-run-1" || obs["attempt"] != float64(1) {
		t.Fatalf("observation = %+v", obs)
	}
	if obs["payload"].(map[string]any)["stream"] != "stdout" {
		t.Fatalf("observation payload = %+v", obs["payload"])
	}
	terminated := events[6].(map[string]any)
	if terminated["run_id"] != "M-HOST-run-1" || terminated["attempt"] != float64(1) {
		t.Fatalf("run.terminated = %+v", terminated)
	}

	code, env = runDB(t, db, "mission", "attempts", "--id", "M-HOST")
	if code != ExitOK {
		t.Fatalf("attempts exit = %d", code)
	}
	attempts := resultMap(t, env)["attempts"].([]any)
	if len(attempts) != 1 {
		t.Fatalf("attempts = %+v", attempts)
	}
	if got := attempts[0].(map[string]any); got["host"] != "fake" {
		t.Fatalf("stored attempt = %+v", got)
	}
}

func TestMissionRunFakeHostOutcomes(t *testing.T) {
	cases := []struct {
		scenario   string
		wantExit   int
		wantKind   string
		wantState  string
		wantResult string
		wantObs    float64
	}{
		{"failure", ExitFailed, "worker_failed", "Failed", "failed", 1},
		{"crash", ExitFailed, "worker_signaled", "Failed", "signaled", 0},
		{"timeout", ExitFailed, "worker_timed_out", "Failed", "timed_out", 0},
	}
	for _, tc := range cases {
		t.Run(tc.scenario, func(t *testing.T) {
			db := dbPath(t)
			readyCLI(t, db, "M-HOST")
			src := newSource(t)
			ws := filepath.Join(t.TempDir(), "workspace")
			code, env := runDB(t, db, "mission", "run", "--id", "M-HOST", "--source", src, "--workspace", ws,
				"--host", "fake", "--scenario", tc.scenario)
			if code != tc.wantExit {
				t.Fatalf("exit = %d, want %d: %+v", code, tc.wantExit, env)
			}
			if env.Error == nil || env.Error.Kind != tc.wantKind {
				t.Fatalf("error = %+v", env.Error)
			}
			res := resultMap(t, env)
			if res["outcome"] != tc.wantResult || res["observations"] != tc.wantObs {
				t.Fatalf("result = %+v", res)
			}
			m := res["mission"].(map[string]any)
			if m["state"] != tc.wantState {
				t.Fatalf("mission = %+v", m)
			}
			att := res["attempt"].(map[string]any)
			if att["outcome"] != tc.wantResult || att["ended_at"] == nil || att["host"] != "fake" {
				t.Fatalf("attempt = %+v", att)
			}
			ev := res["event"].(map[string]any)
			if ev["type"] != "run.terminated" || ev["payload"].(map[string]any)["outcome"] != tc.wantResult {
				t.Fatalf("event = %+v", ev)
			}
			code, env = runDB(t, db, "mission", "events", "--id", "M-HOST")
			if code != ExitOK {
				t.Fatalf("events exit = %d", code)
			}
			events := resultMap(t, env)["events"].([]any)
			last := events[len(events)-1].(map[string]any)
			if last["type"] != "run.terminated" {
				t.Fatalf("last event = %+v", last)
			}
			started, terminated := 0, 0
			for _, raw := range events {
				switch raw.(map[string]any)["type"] {
				case "run.started":
					started++
				case "run.terminated":
					terminated++
				}
			}
			if started != 1 || terminated != 1 {
				t.Fatalf("run.started=%d run.terminated=%d", started, terminated)
			}
		})
	}
}

func TestMissionRunHostRefusalsLeaveNoState(t *testing.T) {
	cases := []struct {
		name     string
		args     []string
		wantCode int
	}{
		{"unknown host", []string{"--host", "ghost"}, ExitUsage},
		{"unknown scenario", []string{"--host", "fake", "--scenario", "party"}, ExitUsage},
		{"scenario on local", []string{"--scenario", "success", "--", "true"}, ExitUsage},
		{"assignment on local", []string{"--assignment", "A-1", "--", "true"}, ExitUsage},
		{"native host claude without opt-in", []string{"--host", "claude-code"}, ExitUsage},
		{"native host codex without opt-in", []string{"--host", "codex"}, ExitUsage},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db := filepath.Join(t.TempDir(), ".orch", "state.db")
			readyCLI(t, db, "M-HOST")
			src := newSource(t)
			ws := filepath.Join(t.TempDir(), "workspace")
			args := []string{"mission", "run", "--id", "M-HOST", "--source", src, "--workspace", ws}
			args = append(args, tc.args...)
			code, env := runDB(t, db, args...)
			if code != tc.wantCode || env.OK || env.Error == nil {
				t.Fatalf("run: exit = %d, env = %+v", code, env)
			}
			if _, err := os.Stat(ws); !os.IsNotExist(err) {
				t.Fatalf("workspace created by refused host run: %v", err)
			}
			code, env = runDB(t, db, "mission", "show", "--id", "M-HOST")
			if code != ExitOK || resultMap(t, env)["state"] != "Ready" || resultMap(t, env)["revision"] != float64(2) {
				t.Fatalf("mission changed: %+v", env)
			}
		})
	}
	// Usage errors for unknown host/scenario happen before opening the store or
	// creating a workspace.
	db := filepath.Join(t.TempDir(), ".orch", "state.db")
	var stdout, stderr bytes.Buffer
	app := newTestApp(&stdout, &stderr)
	app.DBPath = db
	code := app.Run([]string{"--json", "mission", "run", "--host", "ghost", "--id", "M-1",
		"--source", t.TempDir(), "--workspace", filepath.Join(t.TempDir(), "ws")})
	if code != ExitUsage {
		t.Fatalf("exit = %d, want %d", code, ExitUsage)
	}
	if _, err := os.Stat(db); !os.IsNotExist(err) {
		t.Fatalf("usage error created database: %v", err)
	}
}

func TestMissionRunNativeFlagRefusalsLeaveNoState(t *testing.T) {
	oversize := filepath.Join(t.TempDir(), "oversize-prompt")
	if err := os.WriteFile(oversize, bytes.Repeat([]byte("x"), maxNativePromptBytes+1), 0o600); err != nil {
		t.Fatal(err)
	}
	missingFile := filepath.Join(t.TempDir(), "missing-prompt")
	cases := []struct {
		name string
		args []string
	}{
		{"claude without opt-in", []string{"--host", "claude", "--prompt", "do work", "--timeout", "30s"}},
		{"codex without opt-in", []string{"--host", "codex", "--prompt", "do work", "--timeout", "30s"}},
		{"native without prompt", []string{"--host", "claude", "--native-opt-in", "--timeout", "30s"}},
		{"native with both prompts", []string{"--host", "claude", "--native-opt-in", "--prompt", "do work", "--prompt-file", oversize, "--timeout", "30s"}},
		{"native without timeout", []string{"--host", "claude", "--native-opt-in", "--prompt", "do work"}},
		{"native with argv", []string{"--host", "claude", "--native-opt-in", "--prompt", "do work", "--timeout", "30s", "--", "tool"}},
		{"native with scenario", []string{"--host", "claude", "--native-opt-in", "--prompt", "do work", "--timeout", "30s", "--scenario", "success"}},
		{"fake with prompt", []string{"--host", "fake", "--prompt", "do work"}},
		{"fake with prompt-file", []string{"--host", "fake", "--prompt-file", oversize}},
		{"fake with native opt-in", []string{"--host", "fake", "--native-opt-in"}},
		{"fake with isolate", []string{"--host", "fake", "--isolate"}},
		{"native with isolate", []string{"--host", "claude", "--native-opt-in", "--prompt", "do work", "--timeout", "30s", "--isolate"}},
		{"local with native opt-in", []string{"--native-opt-in", "--", "true"}},
		{"local with prompt", []string{"--prompt", "do work", "--", "true"}},
		{"local with assignment", []string{"--assignment", "A-1", "--", "true"}},
		{"unreadable prompt file", []string{"--host", "codex", "--native-opt-in", "--prompt-file", missingFile, "--timeout", "30s"}},
		{"empty prompt", []string{"--host", "codex", "--native-opt-in", "--prompt", "   ", "--timeout", "30s"}},
		{"oversize prompt file", []string{"--host", "codex", "--native-opt-in", "--prompt-file", oversize, "--timeout", "30s"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db := filepath.Join(t.TempDir(), ".orch", "state.db")
			readyCLI(t, db, "M-HOST")
			src := newSource(t)
			ws := filepath.Join(t.TempDir(), "workspace")
			args := []string{"mission", "run", "--id", "M-HOST", "--source", src, "--workspace", ws}
			args = append(args, tc.args...)
			code, env := runDB(t, db, args...)
			if code != ExitUsage || env.OK || env.Error == nil || env.Error.Kind != "usage" {
				t.Fatalf("run: exit = %d env = %+v", code, env)
			}
			if _, err := os.Stat(ws); !os.IsNotExist(err) {
				t.Fatalf("refused run created workspace: %v", err)
			}
			code, env = runDB(t, db, "mission", "show", "--id", "M-HOST")
			if code != ExitOK || resultMap(t, env)["state"] != "Ready" || resultMap(t, env)["revision"] != float64(2) {
				t.Fatalf("mission changed: %+v", env)
			}
		})
	}
}

func TestMissionRunNativeHostLaunchesThroughAdapter(t *testing.T) {
	cases := []struct {
		name     string
		hostArg  string
		hostName string
		direct   bool
	}{
		{"claude prompt file", "claude", "claude-code", false},
		{"codex prompt text", "codex", "codex", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db := dbPath(t)
			readyCLI(t, db, "M-NATIVE")
			src := newSource(t)
			ws := filepath.Join(t.TempDir(), "workspace")
			const secretPrompt = "top-secret-native-prompt-123"
			var captured []host.LaunchSpec
			adapter := scriptedHost{
				name: tc.hostName,
				events: func(spec host.LaunchSpec) []host.Event {
					captured = append(captured, spec)
					return []host.Event{
						scriptEvent(spec, 1, "ev-1", "run.started", map[string]any{"session_id": "sess-native-1"}),
						scriptEvent(spec, 2, "ev-2", "run.output", map[string]any{"stream": "stdout", "text_sha256": "digest"}),
						scriptEvent(spec, 3, "ev-3", "run.terminated", map[string]any{"outcome": "exited", "exit_code": 0, "session_id": "sess-native-1"}),
					}
				},
			}
			app := newTestApp(&bytes.Buffer{}, &bytes.Buffer{})
			app.DBPath = db
			if tc.hostName == "claude-code" {
				app.Claude = adapter
			} else {
				app.Codex = adapter
			}
			args := []string{"mission", "run", "--id", "M-NATIVE", "--source", src, "--workspace", ws,
				"--host", tc.hostArg, "--native-opt-in", "--assignment", "A-9", "--timeout", "30s"}
			if tc.direct {
				args = append(args, "--prompt", secretPrompt)
			} else {
				promptPath := filepath.Join(t.TempDir(), "prompt.txt")
				if err := os.WriteFile(promptPath, []byte(secretPrompt), 0o600); err != nil {
					t.Fatal(err)
				}
				args = append(args, "--prompt-file", promptPath)
			}
			before := time.Now()
			code, env := runApp(t, app, args...)
			if code != ExitOK || !env.OK {
				t.Fatalf("run: exit = %d env = %+v", code, env)
			}
			res := resultMap(t, env)
			if res["outcome"] != "exited" || res["host"] != tc.hostName || res["assignment"] != "A-9" ||
				res["scenario"] != "" || res["observations"] != float64(1) {
				t.Fatalf("result = %+v", res)
			}
			att := res["attempt"].(map[string]any)
			if att["host"] != tc.hostName || att["native_session_id"] != "sess-native-1" || att["outcome"] != "exited" {
				t.Fatalf("attempt = %+v", att)
			}
			if len(att["argv"].([]any)) != 0 {
				t.Fatalf("native attempt argv = %+v, want empty", att["argv"])
			}
			if len(captured) != 1 {
				t.Fatalf("captured launches = %d, want 1", len(captured))
			}
			spec := captured[0]
			if spec.MissionID != "M-NATIVE" || spec.AssignmentID != "A-9" || spec.Workspace != ws ||
				spec.Prompt != secretPrompt || len(spec.Argv) != 0 || spec.Scenario != "" ||
				spec.RunID != "M-NATIVE-run-1" || spec.Attempt != 1 {
				t.Fatalf("launch spec = %+v", spec)
			}
			if spec.Deadline.Before(before.Add(25*time.Second)) || spec.Deadline.After(time.Now().Add(35*time.Second)) {
				t.Fatalf("deadline = %s, want about 30s from now", spec.Deadline)
			}
			code, env = runDB(t, db, "mission", "events", "--id", "M-NATIVE")
			if code != ExitOK {
				t.Fatal("events failed")
			}
			encoded, err := json.Marshal(env)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(encoded, []byte(secretPrompt)) {
				t.Fatalf("prompt leaked into mission events: %s", encoded)
			}
			events := resultMap(t, env)["events"].([]any)
			started, terminated := 0, 0
			for _, raw := range events {
				switch raw.(map[string]any)["type"] {
				case "run.started":
					payload := raw.(map[string]any)["payload"].(map[string]any)
					if payload["base_revision"] != res["revision"] || !strings.HasPrefix(fmt.Sprint(payload["base_digest"]), "sha256:") {
						t.Fatalf("missing controller baseline: %+v", payload)
					}
					started++
				case "run.terminated":
					terminated++
				}
			}
			if started != 1 || terminated != 1 {
				t.Fatalf("run.started=%d run.terminated=%d", started, terminated)
			}
			if !strings.Contains(string(encoded), tc.hostName) {
				t.Fatalf("host name %q not recorded in events", tc.hostName)
			}
		})
	}
}

func TestMissionRunNativeHostRefusesBeforeStateWhenUnavailable(t *testing.T) {
	t.Run("probe unsupported", func(t *testing.T) {
		db := filepath.Join(t.TempDir(), ".orch", "state.db")
		readyCLI(t, db, "M-NATIVE")
		src := newSource(t)
		ws := filepath.Join(t.TempDir(), "workspace")
		app := newTestApp(&bytes.Buffer{}, &bytes.Buffer{})
		app.DBPath = db
		app.Codex = scriptedHost{name: "codex", probeUnsupported: true, probeDetail: "isolation boundary unavailable: missing boundary"}
		code, env := runApp(t, app, "mission", "run", "--id", "M-NATIVE", "--source", src, "--workspace", ws,
			"--host", "codex", "--native-opt-in", "--prompt", "do work", "--timeout", "30s")
		if code != ExitUnsupported || env.OK || env.Error == nil || env.Error.Kind != "unsupported" ||
			!strings.Contains(env.Error.Message, "isolation boundary unavailable: missing boundary") {
			t.Fatalf("run: exit = %d env = %+v", code, env)
		}
		if _, err := os.Stat(ws); !os.IsNotExist(err) {
			t.Fatalf("unavailable native host created workspace: %v", err)
		}
		code, env = runDB(t, db, "mission", "show", "--id", "M-NATIVE")
		if code != ExitOK || resultMap(t, env)["state"] != "Ready" || resultMap(t, env)["revision"] != float64(2) {
			t.Fatalf("mission changed: %+v", env)
		}
	})

	t.Run("missing adapter", func(t *testing.T) {
		db := filepath.Join(t.TempDir(), ".orch", "state.db")
		readyCLI(t, db, "M-NATIVE")
		src := newSource(t)
		ws := filepath.Join(t.TempDir(), "workspace")
		app := newTestApp(&bytes.Buffer{}, &bytes.Buffer{})
		app.DBPath = db
		app.Claude = nil
		code, env := runApp(t, app, "mission", "run", "--id", "M-NATIVE", "--source", src, "--workspace", ws,
			"--host", "claude-code", "--native-opt-in", "--prompt", "do work", "--timeout", "30s")
		if code != ExitUnsupported || env.OK || env.Error == nil || env.Error.Kind != "unsupported" {
			t.Fatalf("run: exit = %d env = %+v", code, env)
		}
		if _, err := os.Stat(ws); !os.IsNotExist(err) {
			t.Fatalf("missing native adapter created workspace: %v", err)
		}
	})
}

func TestMissionRunNativeHostStartFailureRecordsAttempt(t *testing.T) {
	db := dbPath(t)
	readyCLI(t, db, "M-NATIVE")
	src := newSource(t)
	ws := filepath.Join(t.TempDir(), "workspace")
	app := newTestApp(&bytes.Buffer{}, &bytes.Buffer{})
	app.DBPath = db
	app.Claude = scriptedHost{name: "claude-code", startErr: fmt.Errorf("%w: boundary disappeared", host.ErrIsolationUnavailable)}
	code, env := runApp(t, app, "mission", "run", "--id", "M-NATIVE", "--source", src, "--workspace", ws,
		"--host", "claude", "--native-opt-in", "--prompt", "do work", "--timeout", "30s")
	if code != ExitFailed || env.OK || env.Error == nil || env.Error.Kind != "host_failed" ||
		!strings.Contains(env.Error.Message, "boundary disappeared") {
		t.Fatalf("run: exit = %d env = %+v", code, env)
	}
	res := resultMap(t, env)
	if res["outcome"] != "failed" || res["host"] != "claude-code" {
		t.Fatalf("result = %+v", res)
	}
	att := res["attempt"].(map[string]any)
	if att["host"] != "claude-code" || att["outcome"] != "failed" || att["ended_at"] == nil ||
		!strings.Contains(att["reason"].(string), "host could not start") {
		t.Fatalf("attempt = %+v", att)
	}
	if _, err := os.Stat(ws); err != nil {
		t.Fatalf("recorded attempt workspace missing: %v", err)
	}
}

type scriptedHost struct {
	name             string
	probeUnsupported bool
	probeDetail      string
	events           func(spec host.LaunchSpec) []host.Event
	stopErr          error
	startErr         error
}

func (h scriptedHost) hostName() string {
	if h.name == "" {
		return "fake"
	}
	return h.name
}

func (h scriptedHost) Probe() host.Capabilities {
	launch := host.Enforced
	if h.probeUnsupported {
		launch = host.Unsupported
	}
	return host.Capabilities{Host: h.hostName(), Version: "scripted", Launch: launch, Resume: host.Unsupported, Stop: host.Enforced, EventStream: host.Enforced, Detail: h.probeDetail}
}

func (h scriptedHost) Start(spec host.LaunchSpec) (host.RunHandle, <-chan host.Event, error) {
	if h.startErr != nil {
		return host.RunHandle{}, nil, h.startErr
	}
	handle := host.RunHandle{RunID: spec.RunID, Attempt: spec.Attempt, Host: h.hostName()}
	events := h.events(spec)
	if events == nil {
		return handle, nil, nil
	}
	stream := make(chan host.Event, len(events))
	for _, ev := range events {
		if ev.Timestamp.IsZero() {
			ev.Timestamp = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		}
		stream <- ev
	}
	close(stream)
	return handle, stream, nil
}

func (h scriptedHost) Resume(spec host.ResumeSpec) (host.RunHandle, <-chan host.Event, error) {
	return host.RunHandle{}, nil, host.ErrUnsupported
}

func (h scriptedHost) Stop(handle host.RunHandle) error { return h.stopErr }

func scriptEvent(spec host.LaunchSpec, seq int64, id, typ string, payload map[string]any) host.Event {
	return host.Event{
		SchemaVersion: "1", EventID: id, MissionID: spec.MissionID, RunID: spec.RunID,
		Attempt: spec.Attempt, Sequence: seq, Source: "host.fake", Type: typ, Payload: payload,
	}
}

func TestMissionRunHostControllerProtections(t *testing.T) {
	t.Run("idempotent duplicate observation", func(t *testing.T) {
		db := dbPath(t)
		readyCLI(t, db, "M-HOST")
		src := newSource(t)
		ws := filepath.Join(t.TempDir(), "workspace")
		adapter := scriptedHost{events: func(spec host.LaunchSpec) []host.Event {
			obs := map[string]any{"stream": "stdout", "text_sha256": "abc"}
			return []host.Event{
				scriptEvent(spec, 1, "ev-1", "run.started", map[string]any{}),
				scriptEvent(spec, 2, "ev-2", "run.output", obs),
				scriptEvent(spec, 2, "ev-2", "run.output", map[string]any{"stream": "stdout", "text_sha256": "abc"}),
				scriptEvent(spec, 3, "ev-3", "run.terminated", map[string]any{"outcome": "exited", "exit_code": 0}),
			}
		}}
		app := newTestApp(&bytes.Buffer{}, &bytes.Buffer{})
		app.DBPath = db
		app.Fake = adapter
		code, env := runApp(t, app, "mission", "run", "--id", "M-HOST", "--source", src, "--workspace", ws, "--host", "fake")
		if code != ExitOK || !env.OK {
			t.Fatalf("run: exit = %d env = %+v", code, env)
		}
		res := resultMap(t, env)
		if res["observations"] != float64(1) {
			t.Fatalf("observations = %v, want 1", res["observations"])
		}
		code, env = runDB(t, db, "mission", "events", "--id", "M-HOST")
		if code != ExitOK {
			t.Fatal("events failed")
		}
		events := resultMap(t, env)["events"].([]any)
		outputs, terminated := 0, 0
		for _, raw := range events {
			switch raw.(map[string]any)["type"] {
			case "run.output":
				outputs++
			case "run.terminated":
				terminated++
			}
		}
		if outputs != 1 || terminated != 1 {
			t.Fatalf("outputs=%d terminated=%d events=%+v", outputs, terminated, events)
		}
	})

	t.Run("conflicting observation", func(t *testing.T) {
		db := dbPath(t)
		readyCLI(t, db, "M-HOST")
		src := newSource(t)
		ws := filepath.Join(t.TempDir(), "workspace")
		adapter := scriptedHost{events: func(spec host.LaunchSpec) []host.Event {
			return []host.Event{
				scriptEvent(spec, 1, "ev-1", "run.started", map[string]any{}),
				scriptEvent(spec, 2, "ev-2", "run.output", map[string]any{"stream": "stdout"}),
				scriptEvent(spec, 2, "ev-2", "run.output", map[string]any{"stream": "stderr"}),
				scriptEvent(spec, 3, "ev-3", "run.terminated", map[string]any{"outcome": "exited", "exit_code": 0}),
			}
		}}
		app := newTestApp(&bytes.Buffer{}, &bytes.Buffer{})
		app.DBPath = db
		app.Fake = adapter
		code, env := runApp(t, app, "mission", "run", "--id", "M-HOST", "--source", src, "--workspace", ws, "--host", "fake")
		if code != ExitFailed || env.Error == nil || env.Error.Kind != "store" {
			t.Fatalf("run: exit = %d env = %+v", code, env)
		}
		res := resultMap(t, env)
		if res["outcome"] != "failed" {
			t.Fatalf("outcome = %v", res["outcome"])
		}
		att := res["attempt"].(map[string]any)
		if att["outcome"] != "failed" || att["ended_at"] == nil || !strings.Contains(att["reason"].(string), "observation") {
			t.Fatalf("attempt = %+v", att)
		}
	})

	t.Run("duplicate and missing terminal are protocol failures", func(t *testing.T) {
		for name, events := range map[string]func(spec host.LaunchSpec) []host.Event{
			"duplicate started": func(spec host.LaunchSpec) []host.Event {
				return []host.Event{
					scriptEvent(spec, 1, "ev-1", "run.started", map[string]any{}),
					scriptEvent(spec, 2, "ev-2", "run.started", map[string]any{}),
					scriptEvent(spec, 3, "ev-3", "run.terminated", map[string]any{"outcome": "exited", "exit_code": 0}),
				}
			},
			"duplicate terminated": func(spec host.LaunchSpec) []host.Event {
				return []host.Event{
					scriptEvent(spec, 1, "ev-1", "run.started", map[string]any{}),
					scriptEvent(spec, 2, "ev-2", "run.terminated", map[string]any{"outcome": "exited", "exit_code": 0}),
					scriptEvent(spec, 3, "ev-3", "run.terminated", map[string]any{"outcome": "failed", "exit_code": 1}),
				}
			},
			"missing terminated": func(spec host.LaunchSpec) []host.Event {
				return []host.Event{
					scriptEvent(spec, 1, "ev-1", "run.started", map[string]any{}),
					scriptEvent(spec, 2, "ev-2", "run.output", map[string]any{"stream": "stdout"}),
				}
			},
		} {
			t.Run(name, func(t *testing.T) {
				db := dbPath(t)
				readyCLI(t, db, "M-HOST")
				src := newSource(t)
				ws := filepath.Join(t.TempDir(), "workspace")
				adapter := scriptedHost{events: events}
				app := newTestApp(&bytes.Buffer{}, &bytes.Buffer{})
				app.DBPath = db
				app.Fake = adapter
				code, env := runApp(t, app, "mission", "run", "--id", "M-HOST", "--source", src, "--workspace", ws, "--host", "fake")
				if code != ExitFailed || env.Error == nil || env.Error.Kind != "host_failed" {
					t.Fatalf("run: exit = %d env = %+v", code, env)
				}
				res := resultMap(t, env)
				att := res["attempt"].(map[string]any)
				if res["outcome"] != "failed" || att["ended_at"] == nil || !strings.Contains(att["reason"].(string), "host protocol error") {
					t.Fatalf("result = %+v attempt = %+v", res, att)
				}
				// Controller-owned events are never duplicated by adapter copies.
				code, env = runDB(t, db, "mission", "events", "--id", "M-HOST")
				if code != ExitOK {
					t.Fatal("events failed")
				}
				started, terminated := 0, 0
				events := resultMap(t, env)["events"].([]any)
				for _, raw := range events {
					switch raw.(map[string]any)["type"] {
					case "run.started":
						started++
					case "run.terminated":
						terminated++
					}
				}
				if started != 1 || terminated != 1 {
					t.Fatalf("started=%d terminated=%d events=%+v", started, terminated, events)
				}
			})
		}
	})

	t.Run("native session recorded durably", func(t *testing.T) {
		db := dbPath(t)
		readyCLI(t, db, "M-HOST")
		src := newSource(t)
		ws := filepath.Join(t.TempDir(), "workspace")
		adapter := scriptedHost{events: func(spec host.LaunchSpec) []host.Event {
			return []host.Event{
				scriptEvent(spec, 1, "ev-1", "run.started", map[string]any{}),
				scriptEvent(spec, 2, "ev-2", "session.started", map[string]any{"session_id": "sess-cli-1"}),
				scriptEvent(spec, 3, "ev-3", "run.terminated", map[string]any{"outcome": "exited", "exit_code": 0, "session_id": "sess-cli-1"}),
			}
		}}
		app := newTestApp(&bytes.Buffer{}, &bytes.Buffer{})
		app.DBPath = db
		app.Fake = adapter
		code, env := runApp(t, app, "mission", "run", "--id", "M-HOST", "--source", src, "--workspace", ws, "--host", "fake")
		if code != ExitOK || !env.OK {
			t.Fatalf("run: exit = %d env = %+v", code, env)
		}
		att := resultMap(t, env)["attempt"].(map[string]any)
		if att["native_session_id"] != "sess-cli-1" {
			t.Fatalf("attempt = %+v", att)
		}
	})

	t.Run("start failure closes attempt", func(t *testing.T) {
		db := dbPath(t)
		readyCLI(t, db, "M-HOST")
		src := newSource(t)
		ws := filepath.Join(t.TempDir(), "workspace")
		adapter := scriptedHost{startErr: errors.New("boom")}
		app := newTestApp(&bytes.Buffer{}, &bytes.Buffer{})
		app.DBPath = db
		app.Fake = adapter
		code, env := runApp(t, app, "mission", "run", "--id", "M-HOST", "--source", src, "--workspace", ws, "--host", "fake")
		if code != ExitFailed || env.Error == nil || env.Error.Kind != "host_failed" {
			t.Fatalf("run: exit = %d env = %+v", code, env)
		}
		att := resultMap(t, env)["attempt"].(map[string]any)
		if att["outcome"] != "failed" || att["ended_at"] == nil || !strings.Contains(att["reason"].(string), "boom") {
			t.Fatalf("attempt = %+v", att)
		}
	})
}
