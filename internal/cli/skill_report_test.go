package cli

import (
	"fmt"
	"testing"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
)

func TestSkillReportBinding(t *testing.T) {
	start := mission.Event{MissionID: "M", RunID: "R", Attempt: 1, Sequence: 1, Payload: map[string]any{"host": "claude-code"}}
	in := map[string]string{"skill-b": textDigest("second"), "skill-a": textDigest("first"), "skill-c": textDigest("last"), "profiles": textDigest("private")}
	_, spec := reportSpec(in)
	in[reportInput] = textDigest(spec)
	event := func(first string) mission.Event {
		text := fmt.Sprintf("orch-skills/v1 skill-a@%s=%s skill-b@%s=skipped skill-c@%s=unknown", in["skill-a"], first, in["skill-b"], in["skill-c"])
		return mission.Event{MissionID: "M", EventID: first, RunID: "R", Attempt: 1, Sequence: 2, Source: "host.claude", Type: "run.output", Payload: map[string]any{"stream": "assistant", "text_bytes": float64(len(text)), "text_sha256": textDigest(text)[7:]}}
	}
	check := func(events ...mission.Event) map[string]skillReport { return reportedSkills(start, in, events) }
	a, b := event("used"), event("skipped")
	got := check(a, a)
	if len(got) != 3 || got["skill-a"] != (skillReport{"used", "used"}) || got["skill-b"].state != "skipped" || got["skill-c"].state != "unknown" {
		t.Fatal(got)
	}
	got = check(a, b, a)
	if got["skill-a"] != (skillReport{state: "conflicting"}) || got["skill-b"].state != "skipped" {
		t.Fatal(got)
	}
	for _, mutate := range []func(*mission.Event){
		func(e *mission.Event) { e.Source = "host.codex" }, func(e *mission.Event) { e.Type = "run.reasoning" },
		func(e *mission.Event) { e.Attempt++ }, func(e *mission.Event) { e.RunID = "other" }, func(e *mission.Event) { e.MissionID = "other" },
		func(e *mission.Event) { e.Sequence = 1 }, func(e *mission.Event) { e.Payload["stream"] = "stderr" },
		func(e *mission.Event) { e.Payload["text_bytes"] = float64(1) },
	} {
		e := event("used")
		mutate(&e)
		if len(check(e)) != 0 {
			t.Fatal("foreign event", e)
		}
	}
	delete(in, reportInput)
	if len(check(a)) != 0 {
		t.Fatal("unsolicited")
	}
	in["skill-a"] = textDigest("changed")
	_, spec = reportSpec(in)
	in[reportInput] = textDigest(spec)
	if len(check(a)) != 0 {
		t.Fatal("old version")
	}
}
