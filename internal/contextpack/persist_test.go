package contextpack

import (
	"bytes"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"testing"
)

func TestPersist(t *testing.T) {
	m := mission.Mission{ID: "M", Revision: 2, Goal: sample().Goal}
	o := Options{Format: "auto", Scope: "project", Budget: 4096}
	ns := []store.Note{{Scope: "project", ID: "N", Revision: 1, Body: "unique note contents"}}
	first, e := Continue(nil, "", m, ns, o)
	if e != nil {
		t.Fatal(e)
	}
	cp, e := first.Confirm("native")
	if e != nil {
		t.Fatal(e)
	}
	b, e := cp.Encode()
	if e != nil || bytes.Contains(b, []byte(ns[0].Body)) {
		t.Fatal(e)
	}
	if _, e = Restore(b, "wrong"); e == nil {
		t.Fatal("foreign session")
	}
	restored, e := Restore(b, "native")
	if e != nil {
		t.Fatal(e)
	}
	r, e := Continue(restored, "native", m, ns, o)
	if e != nil || r.Reused != 1 {
		t.Fatal(e)
	}
	b[len(b)/2] ^= 1
	if _, e = Restore(b, "native"); e == nil {
		t.Fatal("corrupt bytes")
	}
}
