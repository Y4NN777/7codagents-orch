package contextpack

import (
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"testing"
)

func TestEconomy(t *testing.T) {
	m := mission.Mission{ID: "M", Revision: 2, Goal: sample().Goal}
	o := Options{Format: "auto", Scope: "project", Budget: 8192, Tokens: TokenBudget{Model: "gpt-5.6-luna", Window: 4096}}
	a := History{Workload: "release", Basis: "estimated"}
	add := func(id, format, mode string, cost float64, ok bool) {
		a.Rows = append(a.Rows, Observation{ID: id, Model: o.Tokens.Model, Workload: a.Workload, Basis: a.Basis, Format: format, Mode: mode, USD: cost, Verified: ok})
	}
	for _, n := range []string{"a", "b"} {
		add(n+"1", "markdown", "full", 0.09, true)
		add(n+"2", "json", "full", 0.01, true)
		add(n+"3", "toon", "delta", 0.01, true)
		add(n+"4", "toon", "focused", 0.005, true)
	}
	add("fail", "toon", "delta", 0.01, false)
	o.History = &a
	r, e := Compile(m, nil, o)
	if e != nil || r.Format != "json" || r.Economy == nil {
		t.Fatal(e, r.Format)
	}
	summary := o
	summary.Inputs = []Input{{ID: "session-summary", Body: "previous notes"}}
	if got, err := Compile(m, nil, summary); err != nil || got.Economy != nil {
		t.Fatal("full prompt history influenced summary", got.Economy, err)
	}
	for _, id := range []string{"sum1", "sum2"} {
		add(id, "toon", "summary", 0.02, true)
	}
	if got, err := Compile(m, nil, summary); err != nil || got.Economy == nil || got.Economy.Mode != "summary" || got.Format != "toon" {
		t.Fatal("summary mode", got.Economy, err)
	}
	for _, base := range []Options{o, summary} {
		reported := base
		reported.Inputs = append(reported.Inputs, Input{ID: "usage-report", Body: "self-report"})
		if got, err := Compile(m, nil, reported); err != nil || got.Economy != nil {
			t.Fatal("unreported history influenced skill reports", got.Economy, err)
		}
		mode := "full+reports"
		if len(base.Inputs) > 0 {
			mode = "summary+reports"
		}
		for _, id := range []string{"1", "2"} {
			add(mode+id, "markdown", mode, 0.03, true)
		}
		if got, err := Compile(m, nil, reported); err != nil || got.Economy == nil || got.Economy.Mode != mode || got.Format != "markdown" {
			t.Fatal(mode, got.Economy, err)
		}
	}
	o.Prefer = "markdown"
	r, e = Compile(m, nil, o)
	if e != nil || r.Format != "markdown" {
		t.Fatal(e, r.Format)
	}
	o.Prefer = ""
	ns := []store.Note{{ID: "N", Scope: "project", Body: "source"}}
	t1, e := Continue(nil, "", m, ns, o)
	if e != nil {
		t.Fatal(e)
	}
	cp, e := t1.Confirm("one")
	if e != nil {
		t.Fatal(e)
	}
	a.Focus = []string{"N"}
	t2, e := Continue(cp, "one", m, ns, o)
	if e != nil || t2.Reused != 0 || t2.Economy == nil || t2.Economy.Mode != "focused" {
		t.Fatal(e, t2.Economy)
	}
	a.Rows = append(a.Rows, a.Rows[0])
	if _, e = Compile(m, nil, o); e == nil {
		t.Fatal("duplicate evidence")
	}
}

func TestLearnOnce(t *testing.T) {
	p := t.TempDir() + "/costs"
	v := Observation{ID: "a", Model: "gpt-5.6-luna", Workload: "release", Basis: "estimated", Format: "toon", Mode: "focused", USD: .1, Verified: true}
	for _, id := range []string{"a", "a", "b"} {
		v.ID = id
		if e := Record(p, v); e != nil {
			t.Fatal(e)
		}
	}
	v.Verified = false
	if Record(p, v) == nil {
		t.Fatal("conflicting receipt")
	}
	h, e := ReadHistory(p, "release", "estimated")
	if e != nil || len(h.Rows) != 2 || h.estimate(v.Model, v.Format, v.Mode) == nil {
		t.Fatal(h, e)
	}
	v.ID = "failed"
	if e = Record(p, v); e != nil {
		t.Fatal(e)
	}
	h, e = ReadHistory(p, "release", "estimated")
	if e != nil || h.estimate(v.Model, v.Format, v.Mode) != nil {
		t.Fatal("failure ignored")
	}
}

func TestFinalBillingBasis(t *testing.T) {
	h := History{Workload: "edit", Basis: "billed-codex"}
	for _, id := range []string{"a", "b"} {
		h.Rows = append(h.Rows, Observation{ID: id, Workload: "edit", Basis: h.Basis, Model: "model", Mode: "full", Format: "toon", USD: 0, Verified: true})
	}
	if err := h.validate(); err != nil {
		t.Fatal(err)
	}
	if est := h.estimate("model", "toon", "full"); est == nil || est.Successes != 2 || est.PerSuccess != 0 {
		t.Fatal(est)
	}
	h.Rows[0].Basis = "estimated"
	if h.validate() == nil {
		t.Fatal("implicit zero estimate")
	}
}

func TestEconomyResend(t *testing.T) {
	m := mission.Mission{ID: "M", Revision: 2, Goal: sample().Goal}
	notes := []store.Note{{ID: "active", Scope: "project", Body: "must repeat"}, {ID: "past", Scope: "project", Body: "still known"}}
	h := History{Workload: "release", Basis: "estimated", Focus: []string{"active"}}
	o := Options{History: &h, Scope: "project", Require: []string{"active"}, Format: "auto", Budget: 8192, Tokens: TokenBudget{Model: "gpt-5.6-luna", Window: 4096}}
	add := func(mode, format string, cost float64) {
		for _, suffix := range []string{"a", "b"} {
			h.Rows = append(h.Rows, Observation{ID: mode + suffix, Workload: h.Workload, Basis: h.Basis, Mode: mode, Model: o.Tokens.Model, Format: format, USD: cost, Verified: true})
		}
	}
	add("full", "markdown", .001)
	add("focused", "json", .01)
	first, err := Continue(nil, "", m, notes, o)
	if err != nil || first.Format != "markdown" || first.Economy == nil || first.Economy.Mode != "full" {
		t.Fatal(first.Economy, err)
	}
	cp, err := first.Confirm("session")
	if err != nil {
		t.Fatal(err)
	}
	check := func(mode, format string, reused int) {
		t.Helper()
		next, e := Continue(cp, "session", m, notes, o)
		if e != nil || next.Economy == nil || next.Economy.Mode != mode || next.Format != format || next.Reused != reused || len(next.Sources) != 2-reused {
			t.Errorf("wanted %s %s with %d reused, got %+v reused=%d err=%v", mode, format, reused, next.Economy, next.Reused, e)
		}
	}
	check("focused", "json", 1)
	add("resend", "toon", .0001)
	check("resend", "toon", 0)
	again, err := Continue(nil, "", m, notes, o)
	if err != nil || again.Format != "markdown" {
		t.Error("resume evidence changed first turn", again.Format, err)
	}
	h.Rows = append(h.Rows, Observation{ID: "failure", Workload: h.Workload, Basis: h.Basis, Mode: "resend", Model: o.Tokens.Model, Format: "toon", USD: .001})
	check("focused", "json", 1)
}
