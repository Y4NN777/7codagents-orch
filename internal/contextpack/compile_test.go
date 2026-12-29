package contextpack

import (
	"errors"
	"fmt"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"strings"
	"testing"
)

func TestAdaptive(t *testing.T) {
	m := mission.Mission{ID: "M", Revision: 2, Goal: sample().Goal}
	o := Options{Scope: "project", Format: "auto", Budget: 4096}
	note := func(id, body string) store.Note {
		return store.Note{Scope: o.Scope, ID: id, Mission: "M", SourceRevision: 2, Revision: 1, Body: body, Digest: "digest-" + id}
	}
	rows := []store.Note{note("A", "alpha"), note("B", "alpha"), note("C", "old")}
	rows[2].Stale = true
	a, err := Compile(m, rows, o)
	if err != nil || a.Format != "markdown" || len(a.Sources) != 1 || a.Digest == "" || len(a.Text) != a.Bytes {
		t.Fatal(a, err)
	}
	for i := 0; i < 24; i++ {
		rows = append(rows, note(fmt.Sprintf("T%d", i), fmt.Sprintf("rule %d", i)))
	}
	b, err := Compile(m, rows, o)
	if err != nil || b.Format != "toon" || len(b.Sources) != 25 || b.Digest == a.Digest {
		t.Fatal(b, err)
	}
	o.Require = []string{"T23"}
	o.Budget = a.Bytes + 20
	c, err := Compile(m, rows, o)
	if err != nil || !strings.Contains(c.Text, "rule 23") || c.Bytes > o.Budget || c.Omitted == 0 {
		t.Fatal(c, err)
	}
	o.Require = []string{"C"}
	if _, err := Compile(m, rows, o); !errors.Is(err, ErrRequired) {
		t.Fatal(err)
	}
	o.Require = nil
	o.Budget = 10
	if _, err := Compile(m, rows, o); !errors.Is(err, ErrBudget) {
		t.Fatal(err)
	}
	o.Budget = 4096
	rows[0].Body = "a\x00b"
	if r, err := Compile(m, rows, o); err != nil || r.Format == "toon" || len(r.Sources) != 26 {
		t.Fatal(r, err)
	}
	o.Format = "json"
	rows[0].Scope = "private"
	if _, err := Compile(m, rows, o); err == nil {
		t.Fatal("scope leak")
	}
}
