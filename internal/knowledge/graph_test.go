package knowledge

import (
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"strings"
	"testing"
)

func TestGraph(t *testing.T) {
	m := mission.Mission{ID: "M", Revision: 2, Goal: mission.Goal{Criteria: []mission.Criterion{{ID: "C"}}}}
	g, e := Project("P", m, []mission.Task{{ID: "T"}}, nil, []store.Note{{Mission: "M", ID: "D", Scope: "project", Body: "decision text", SourceRevision: 2, Revision: 1, Digest: "mark"}, {Mission: "M", ID: "hidden", Stale: true}, {Mission: "N", ID: "other"}}, []Run{{ID: "R", Task: "T", Skills: map[string]string{"skill-route": "ver"}}}, []Receipt{{ID: "V", Run: "R", Digest: "hash", Content: "stale", Decision: "BLOCKED", Results: []Check{{ID: "C", Status: "failed"}}}})
	if e != nil {
		t.Fatal(e)
	}
	view, e := g.Around("Task:T", 1)
	if e != nil {
		t.Fatal(e)
	}
	if len(view.Nodes) != 3 {
		t.Fatal(view)
	}
	rdf := g.Turtle()
	for _, s := range []string{"mishkan:Project", "mishkan:Task", "mishkan:Decision", "orch:SkillVersion", "orch:Evidence", "orch:generatedBy", "stale", "failed", "prov:Activity"} {
		if !strings.Contains(rdf, s) {
			t.Fatal(s)
		}
	}
	for _, s := range []string{"hidden", "other", "decision text"} {
		if strings.Contains(rdf, s) {
			t.Fatal(s)
		}
	}
	if _, e = g.Around("Task:missing", 1); e == nil {
		t.Fatal("unknown")
	}
	if _, e = Project("P", m, nil, nil, nil, nil, []Receipt{{ID: "bad"}}); e == nil {
		t.Fatal("unbound evidence")
	}
}
