package contextpack

import (
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"strings"
	"testing"
)

func TestSession(t *testing.T) {
	m := mission.Mission{ID: "M", Revision: 2, Goal: sample().Goal}
	o := Options{Format: "auto", Scope: "project", Budget: 4096}
	ns := []store.Note{{Scope: "project", ID: "N", Revision: 1, Body: strings.Repeat(" unchanged", 122)}, {Scope: "project", ID: "B", Revision: 1, Body: "original"}}
	first, e := Continue(nil, "", m, ns, o)
	if e != nil {
		t.Fatal(e)
	}
	state, e := first.Confirm("session1")
	if e != nil {
		t.Fatal(e)
	}
	ns[1].Body = "updated"
	ns[1].Revision++
	o.Budget = 900
	next, e := Continue(state, "session1", m, ns, o)
	if e != nil || next.Reused != 1 || !strings.Contains(next.Text, "updated") || strings.Contains(next.Text, "unchanged") || !strings.Contains(next.Text, "never deploy") {
		t.Fatal(next, e)
	}
	if _, e = Continue(state, "other", m, ns, o); e == nil {
		t.Fatal("session mismatch")
	}
	if _, e = next.Confirm("other"); e == nil {
		t.Fatal("mismatched acknowledgement")
	}
	ns[0].Stale = true
	if _, e = Continue(state, "session1", m, ns, o); e == nil {
		t.Fatal("revoked source")
	}
}
