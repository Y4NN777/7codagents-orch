package sqlite

import (
	"context"
	"errors"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"testing"
)

func TestScopedNotes(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	create(t, db, "M")
	n := store.Note{Scope: "private", ID: "N", Mission: "M", Body: "first answer"}
	search := func(scope string, want int) {
		t.Helper()
		got, err := db.SearchNotes(ctx, scope, "answer")
		if err != nil || len(got) != want {
			t.Fatal(scope, got, err)
		}
	}
	got, err := db.PutNote(ctx, n, 0)
	if err != nil || got.Revision != 1 || got.Digest == "" {
		t.Fatal(got, err)
	}
	search("private", 1)
	search("project", 0)
	search("shared", 0)
	if err := db.ChangeNote(ctx, "private", "N", 1, "share", "wrong"); err == nil {
		t.Fatal("unreviewed")
	}
	if err := db.ChangeNote(ctx, "private", "N", 1, "share", got.Digest); err != nil {
		t.Fatal(err)
	}
	search("shared", 1)
	n.Body = "correct answer"
	if _, err := db.PutNote(ctx, n, 0); !errors.Is(err, store.ErrStaleRevision) {
		t.Fatal(err)
	}
	if _, err := db.PutNote(ctx, n, 1); err != nil {
		t.Fatal(err)
	}
	search("shared", 0)
	if err := db.ChangeNote(ctx, "private", "N", 2, "share", got.Digest); err == nil {
		t.Fatal("old approval")
	}
	if err := db.ChangeNote(ctx, "private", "N", 2, "delete", ""); err != nil {
		t.Fatal(err)
	}
	search("private", 0)
	if _, err := db.PutNote(ctx, n, 0); err == nil {
		t.Fatal("reused ID")
	}
	n.Scope = "shared"
	if _, err := db.PutNote(ctx, n, 0); err == nil {
		t.Fatal("direct sharing")
	}
	n.Scope = "project"
	n.Mission = "missing"
	if _, err := db.PutNote(ctx, n, 0); err == nil {
		t.Fatal("missing source")
	}
}
