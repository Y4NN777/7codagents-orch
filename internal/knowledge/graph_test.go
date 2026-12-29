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

func TestKnowledgeIdentity(t *testing.T) {
	m := mission.Mission{ID: "M", Revision: 2}
	note := store.Note{Mission: "M", Scope: "project", ID: "routing", Revision: 1, SourceRevision: 2, Digest: "mark"}
	hit := store.SessionMatch{Mission: "M", Run: "R", Scope: "project", Note: "routing", Revision: 1, Digest: "mark"}
	g, err := Project("P", m, nil, nil, []store.Note{note}, []Run{{ID: "R", Selected: []store.SessionMatch{hit}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	id := "Knowledge:project:routing:1@mark"
	view, err := g.Around(id, 1)
	if err != nil {
		t.Fatal(err)
	}
	var refs, uses int
	for _, edge := range view.Edges {
		if edge.To != id {
			continue
		}
		if edge.From == "Mission:M" && edge.Relation == "references" {
			refs++
		}
		if edge.From == "Run:R" && edge.Relation == "uses" {
			uses++
		}
	}
	if refs != 1 || uses != 1 {
		t.Fatalf("disconnected knowledge version: %+v", g)
	}
	for _, n := range g.Nodes {
		if n.Kind == "Knowledge" && (n.ID != id || n.Status != "untrusted") {
			t.Fatal(n)
		}
	}

	short := "Knowledge:project:routing:1"
	if legacy, e := g.Around(short, 0); e != nil || len(legacy.Nodes) != 1 || legacy.Nodes[0].ID != id {
		t.Fatal(legacy, e)
	}
	hit.Digest = "different"
	g, err = Project("P", m, nil, nil, []store.Note{note}, []Run{{ID: "R", Selected: []store.SessionMatch{hit}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, e := g.Around(short, 0); e != ErrGraph {
		t.Fatal("ambiguous reference", e)
	}
	if v, e := g.Around(id, 1); e != nil || len(v.Nodes) != 2 {
		t.Fatal("distinct versions merged", v, e)
	}
}

func TestSkillEvidence(t *testing.T) {
	m := mission.Mission{ID: "M", Revision: 5, Goal: mission.Goal{Criteria: []mission.Criterion{{ID: "C"}}}}
	observation := SkillObservation{Skill: "skill-edit", Status: "verified", Report: "skipped", Event: "E", Receipt: "V", Criterion: "C"}
	run := Run{ID: "R", Skills: map[string]string{"skill-edit": "v1"}, Observations: []SkillObservation{observation}}
	receipt := Receipt{ID: "V", Run: "R", Content: "matching", Decision: "READY", Digest: "artifact", Results: []Check{{ID: "C", Status: "passed"}}}
	project := func(receipts ...Receipt) (Graph, error) { return Project("P", m, nil, nil, nil, []Run{run}, receipts) }
	g, err := project(receipt)
	if err != nil {
		t.Fatal(err)
	}
	view, err := g.Around("SkillObservation:R/skill-edit", 1)
	if err != nil || len(view.Edges) != 5 || len(view.Nodes) != 5 {
		t.Fatal(view, err)
	}
	// An independent pass and a worker's claim about use remain distinct.
	if !strings.Contains(view.Turtle(), `orch:status "skipped"`) || !strings.Contains(view.Turtle(), `orch:status "verified"`) {
		t.Fatal(view)
	}
	newer := receipt
	newer.ID = "new"
	if _, err = project(receipt, newer); err == nil {
		t.Fatal("superseded")
	}
	for _, change := range []func(*Receipt){
		func(v *Receipt) { v.Run = "other" }, func(v *Receipt) { v.Content = "stale" }, func(v *Receipt) { v.Decision = "BLOCKED" },
		func(v *Receipt) { v.Results = nil }, func(v *Receipt) { v.Results = []Check{{ID: "C", Status: "failed"}} },
	} {
		v := receipt
		change(&v)
		if _, err = project(v); err == nil {
			t.Fatal("invalid verification", v)
		}
	}
	run.Skills = nil
	if _, err = project(receipt); err == nil {
		t.Fatal("unselected skill")
	}
}
