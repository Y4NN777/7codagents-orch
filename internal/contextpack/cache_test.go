package contextpack

import (
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"strings"
	"testing"
)

func TestSnapshotCache(t *testing.T) {
	var cache Cache
	m := mission.Mission{ID: "M", Revision: 2, Goal: sample().Goal}
	notes := []store.Note{{Scope: "project", ID: "N", Mission: "M", Revision: 1, SourceRevision: 2, Digest: "one", Body: "before"}}
	opts := Options{Format: "auto", Scope: "project", Budget: 1024}
	first, err := cache.Compile(m, notes, opts)
	if err != nil {
		t.Fatal(err)
	}
	first.Sources[0].ID = "mutated"
	again, err := cache.Compile(m, notes, opts)
	if err != nil || again.Sources[0].ID != "N" || again.Digest != first.Digest {
		t.Fatal(again, err)
	}
	notes[0].Revision++
	notes[0].Body = "after"
	corrected, err := cache.Compile(m, notes, opts)
	if err != nil || corrected.Digest == again.Digest || strings.Contains(corrected.Text, "before") {
		t.Fatal(corrected, err)
	}
	opts.Scope = "private"
	if _, err := cache.Compile(m, notes, opts); err == nil {
		t.Fatal("cached across scopes")
	}
	opts.Scope = "project"
	opts.Format = "json"
	updated, err := cache.Compile(m, notes, opts)
	if err != nil || updated.Format != "json" {
		t.Fatal(updated, err)
	}
	gone, err := cache.Compile(m, nil, opts)
	if err != nil || len(gone.Sources) != 0 || strings.Contains(gone.Text, "after") {
		t.Fatal(gone, err)
	}
}
