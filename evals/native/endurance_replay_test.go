package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Y4NN777/7codagents-orch/internal/contextpack"
)

// Train on fixed arms and the identical first adaptive turn. Freeze evidence
// before any changed prompt. Later output counts only simulate window use.
func checkHeldOutRelease(t *testing.T, model string, h contextpack.History, held []restartRecord) {
	t.Helper()
	if len(h.Rows) != 10 || len(held) != 5 {
		t.Fatal("incomplete split")
	}
	fx, err := newArchivedRelease(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var cp *contextpack.Checkpoint
	session := "held-out"
	used, oldTokens, newTokens := 0, 0, 0
	for i, r := range held {
		available := h
		if i == 0 {
			available.Rows = h.Rows[:9:9]
		}
		turn, name, want, err := fx.render(i, model, cp, session, used, r.Arm, "auto", &available)
		if err != nil {
			t.Fatal(err)
		}
		if r.Strategy != "auto" || r.Turn != i+1 || turn.Reused+len(turn.Sources) != records || sum([]byte(want)) != r.Digest {
			t.Fatal("coverage or target drift", i+1)
		}
		if i == 0 {
			if turn.Reused != 0 || turn.Economy != nil || turn.Digest != r.PromptDigest {
				t.Fatal("unexpected first-turn estimate", turn.Economy)
			}
		} else {
			if turn.Reused != records-len(active) || turn.Economy == nil || turn.Economy.Mode != "focused" || turn.Economy.Samples != 2 {
				t.Fatalf("turn %d reused=%d estimate=%+v", i+1, turn.Reused, turn.Economy)
			}
			for _, id := range active {
				if !slices.ContainsFunc(turn.Sources, func(source contextpack.Source) bool { return source.ID == region(id) }) {
					t.Fatal("missing active region", id)
				}
			}
		}
		oldTokens += r.PromptTokens
		newTokens += turn.Tokens
		t.Logf("%s turn %d %s sent=%d reused=%d tokens=%d archived=%d", r.Provider, i+1, turn.Format, len(turn.Sources), turn.Reused, turn.Tokens, r.PromptTokens)
		if err = os.WriteFile(filepath.Join(fx.work, name), []byte(want), 0600); err != nil {
			t.Fatal(err)
		}
		cp, err = turn.Confirm(session)
		if err != nil {
			t.Fatal(err)
		}
		used += turn.Tokens + int(*r.Tokens.Output)
	}
	if newTokens >= oldTokens {
		t.Fatal("no prompt reduction")
	}
	t.Logf("%s compiled tokens %d vs %d archived", model, newTokens, oldTokens)
}
