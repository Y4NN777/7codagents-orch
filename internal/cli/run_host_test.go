package cli

import (
	"bytes"
	"encoding/json"
	"errors"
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
		{"native host claude", []string{"--host", "claude-code"}, ExitUnsupported},
		{"native host codex", []string{"--host", "codex"}, ExitUnsupported},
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

type scriptedHost struct {
	events   func(spec host.LaunchSpec) []host.Event
	stopErr  error
	startErr error
}

func (scriptedHost) Probe() host.Capabilities {
	return host.Capabilities{Host: "fake", Version: "scripted", Launch: host.Enforced, Resume: host.Unsupported, Stop: host.Enforced, EventStream: host.Enforced}
}

func (h scriptedHost) Start(spec host.LaunchSpec) (host.RunHandle, <-chan host.Event, error) {
	if h.startErr != nil {
		return host.RunHandle{}, nil, h.startErr
	}
	handle := host.RunHandle{RunID: spec.RunID, Attempt: spec.Attempt, Host: "fake"}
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
