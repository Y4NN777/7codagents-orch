package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/Y4NN777/7codagents-orch/internal/contextpack"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

// Reconstruct just the prompt data. The policy label is never used for I/O.
// Synthetic notes omit timestamp-dependent database digests.
func examplesLong(provider, label string, out io.Writer) error {
	enc := json.NewEncoder(out)
	return eachLongExample(provider, label, func(_ int, m mission.Mission, notes []store.Note) error {
		for _, format := range []string{"markdown", "json", "toon", "auto"} {
			r, err := contextpack.Compile(m, notes, contextpack.Options{Format: format, Budget: 65536, Scope: "project"})
			if err != nil {
				return err
			}
			if err := enc.Encode(r); err != nil {
				return err
			}
		}
		return nil
	})
}

func eachLongExample(provider, label string, visit func(int, mission.Mission, []store.Note) error) error {
	if provider != "codex" && provider != "claude-code" || !filepath.IsAbs(label) || filepath.Clean(label) != label {
		return errors.New("expected provider and absolute workspace label")
	}
	base, err := os.MkdirTemp("", "orch-release-replay-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(base)
	t := trial{Provider: provider}
	policy := t.profile(label).Bind()
	var notes []store.Note
	for i := records; i > 0; i-- {
		notes = append(notes, store.Note{Scope: "project", ID: region(i), Mission: "M", Revision: 1, SourceRevision: 2, Body: catalog(i)})
	}

	var parent []string
	for step, name := range columns {
		f, err := longFixture(filepath.Join(base, name), step, parent)
		if err != nil {
			return err
		}
		parent = append(parent, f.want)
		f.goal.Constraints = append(f.goal.Constraints, policy)
		m := mission.Mission{ID: "M", Revision: 2, Goal: f.goal}
		if err := visit(step, m, notes); err != nil {
			return err
		}
	}
	return nil
}
