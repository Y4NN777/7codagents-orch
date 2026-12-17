package sqlite

import (
	"context"
	"encoding/json"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

type eventSchema struct {
	Required             []string `json:"required"`
	AdditionalProperties bool     `json:"additionalProperties"`
	Properties           map[string]struct {
		Type    string `json:"type"`
		Pattern string `json:"pattern"`
		Minimum *int   `json:"minimum"`
	} `json:"properties"`
}

// TestEventsSatisfySchema checks the journal emitted by the run lifecycle
// against schemas/event.schema.json: required fields, closed object, type
// pattern, run identity on execution events and its absence on mission events.
func TestEventsSatisfySchema(t *testing.T) {
	raw, err := os.ReadFile("../../../schemas/event.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var schema eventSchema
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	if schema.AdditionalProperties {
		t.Fatal("schema is expected to be closed")
	}
	typePattern, err := regexp.Compile(schema.Properties["type"].Pattern)
	if err != nil {
		t.Fatal(err)
	}

	db, _ := openTemp(t)
	ctx := context.Background()

	create(t, db, "M-001")
	if _, _, err := db.Transition(ctx, "M-001", 1, mission.Ready, "", at); err != nil {
		t.Fatal(err)
	}
	_, attempt, _, err := db.BeginRun(ctx, "M-001", 2, "/tmp/ws", []string{"true"}, at)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := db.FinishRun(ctx, "M-001", attempt.RunID, store.RunResult{Outcome: store.RunExited}, at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}

	readyMission(t, db, "M-002")
	if _, _, _, err := db.BeginRun(ctx, "M-002", 2, "/tmp/ws", []string{"true"}, at); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := db.ReconcileAttempt(ctx, "M-002", 1, at.Add(time.Minute), func(int, string) store.Liveness { return store.LivenessDead }, true); err != nil {
		t.Fatal(err)
	}

	seen := map[string]bool{}
	for _, id := range []string{"M-001", "M-002"} {
		events, err := db.Events(ctx, id, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, ev := range events {
			seen[ev.Type] = true
			encoded, err := json.Marshal(ev)
			if err != nil {
				t.Fatal(err)
			}
			var object map[string]any
			if err := json.Unmarshal(encoded, &object); err != nil {
				t.Fatal(err)
			}
			for _, key := range schema.Required {
				if _, ok := object[key]; !ok {
					t.Fatalf("%s %s: missing required %q: %s", ev.EventID, ev.Type, key, encoded)
				}
			}
			for key := range object {
				if _, ok := schema.Properties[key]; !ok {
					t.Fatalf("%s %s: unexpected property %q: %s", ev.EventID, ev.Type, key, encoded)
				}
			}
			evType, _ := object["type"].(string)
			if !typePattern.MatchString(evType) {
				t.Fatalf("%s: type %q does not match pattern", ev.EventID, evType)
			}
			if ev.SchemaVersion != "1" {
				t.Fatalf("%s: schema_version = %q", ev.EventID, ev.SchemaVersion)
			}
			switch ev.Type {
			case "run.started", "run.terminated", "run.reconciled":
				runID, ok := object["run_id"].(string)
				if !ok || runID == "" {
					t.Fatalf("%s %s: missing run_id: %s", ev.EventID, ev.Type, encoded)
				}
				attemptNo, ok := object["attempt"].(float64)
				if !ok || attemptNo < 1 {
					t.Fatalf("%s %s: invalid attempt: %s", ev.EventID, ev.Type, encoded)
				}
			default:
				if _, ok := object["run_id"]; ok {
					t.Fatalf("%s %s: mission event carries run_id: %s", ev.EventID, ev.Type, encoded)
				}
				if _, ok := object["attempt"]; ok {
					t.Fatalf("%s %s: mission event carries attempt: %s", ev.EventID, ev.Type, encoded)
				}
			}
		}
	}
	for _, want := range []string{"mission.created", "mission.transitioned", "run.started", "run.terminated", "run.reconciled"} {
		if !seen[want] {
			t.Fatalf("schema test never saw %s", want)
		}
	}
}
