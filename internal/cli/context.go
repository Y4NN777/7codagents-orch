package cli

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

func missionContext(open storeOpener, args []string) (any, error) {
	fs := newFlagSet("mission context")
	id := fs.String("id", "", "mission")
	scope := fs.String("scope", "", "private, project or shared")
	query := fs.String("query", "", "required search terms")
	limit := fs.Int("max-bytes", 16384, "compact result bytes")
	if err := parseFlags(fs, args); err != nil {
		return nil, err
	}
	if !mission.ValidID(*id) || (*scope != "project" && *scope != "private" && *scope != "shared") || strings.TrimSpace(*query) == "" || *limit < 1 || *limit > 1<<20 {
		return nil, usagef("context requires --id --scope --query and a budget of 1 to 1048576 bytes")
	}
	return withStore(open, func(st store.Store) (any, error) {
		ctx := context.Background()
		m, err := st.LoadMission(ctx, *id)
		if err != nil {
			return nil, storeError(err)
		}
		notes := []store.Note{}
		result := map[string]any{"mission_id": m.ID, "revision": m.Revision, "goal": m.Goal, "scope": *scope, "untrusted_notes": notes}
		fits := func() bool {
			result["untrusted_notes"] = notes
			b, err := json.Marshal(result)
			return err == nil && len(b) <= *limit
		}
		if !fits() {
			return nil, &codedError{code: ExitBlocked, kind: "context_budget", err: errors.New("mandatory goal exceeds context budget")}
		}
		matches, err := st.SearchNotes(ctx, *scope, *query)
		if err != nil {
			return nil, storeError(err)
		}
		// Prioritize the current mission, preserving newest-first order within each group.
		sort.SliceStable(matches, func(i, j int) bool { return matches[i].Mission == m.ID && matches[j].Mission != m.ID })
		seen := map[string]bool{}
		for _, n := range matches {
			if n.Stale || seen[n.Body] {
				continue
			}
			notes = append(notes, n)
			if !fits() {
				notes = notes[:len(notes)-1]
				continue
			}
			seen[n.Body] = true
		}
		result["untrusted_notes"] = notes
		current, err := st.LoadMission(ctx, *id)
		if err != nil {
			return nil, storeError(err)
		}
		if current.Revision != m.Revision {
			return nil, storeError(store.ErrStaleRevision)
		}
		return result, nil
	})
}
