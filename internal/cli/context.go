package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"reflect"
	"slices"
	"sort"
	"strings"

	"github.com/Y4NN777/7codagents-orch/internal/contextpack"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

func (a *App) missionContext(open storeOpener, args []string) (any, error) {
	fs := newFlagSet("mission context")
	var x enrichment
	x.flags(fs, "")
	resume := fs.Bool("history-resume", false, "preview a resumed prompt with JSONL history")
	id := fs.String("id", "", "mission")
	scope := fs.String("scope", "", "private, project or shared")
	query := fs.String("query", "", "required search terms")
	format := fs.String("format", "", "auto, json, markdown or toon")
	prefer := fs.String("prefer", "", "preferred auto rendering")
	var require stringList
	fs.Var(&require, "require-note", "required note identifier (repeatable)")
	limit := fs.Int("max-bytes", 16384, "compact result bytes")
	if err := parseFlags(fs, args); err != nil {
		return nil, err
	}
	if !mission.ValidID(*id) || (*scope != "project" && *scope != "private" && *scope != "shared") || strings.TrimSpace(*query) == "" || *limit < 1 || *limit > 1<<20 {
		return nil, usagef("context requires --id --scope --query and a budget of 1 to 1048576 bytes")
	}
	if *resume && (*format == "" || x.history == "" || x.history == "sqlite:start" || x.history == "sqlite:resume") {
		return nil, usagef("--history-resume needs a rendering and a JSONL history")
	}
	if *format != "" {
		o := contextpack.Options{Resumed: *resume, Scope: *scope, Format: *format, Prefer: *prefer, Budget: *limit, Require: require}
		return withStore(open, func(st store.Store) (any, error) { return a.compileCurrent(st, *id, *query, o, x) })
	}
	if x != (enrichment{}) || len(require) > 0 || *prefer != "" {
		return nil, usagef("rendering options require --format")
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

func (a *App) compileCurrent(st store.Store, id, query string, o contextpack.Options, x enrichment) (contextpack.Result, error) {
	ctx := context.Background()
	var empty contextpack.Result
	m, err := st.LoadMission(ctx, id)
	if err != nil {
		return empty, storeError(err)
	}
	notes, err := st.SearchNotes(ctx, o.Scope, query)
	if err != nil {
		return empty, storeError(err)
	}
	task := m.Goal.Statement + " " + query
	o.Tokens = x.tokens
	o.Resumed = o.Resumed || x.history == "sqlite:resume"
	// Summary text derives only from already disclosed managed turns.
	// The admission transaction rechecks their entire source lineage.
	var summary store.SessionSummary
	if x.summary {
		summary, err = st.SummarizeNative(ctx, o.Scope, query, id)
		if err != nil {
			return empty, storeError(err)
		}
		if summary.Runs == 0 {
			return empty, &codedError{code: ExitBlocked, kind: "context_source", err: contextpack.ErrRequired}
		}
	}
	var expected []string
	for _, line := range m.Goal.Constraints {
		if parts := strings.Split(line, ":"); len(parts) == 3 && parts[0] == "skill" && strings.HasPrefix(parts[1], "skill-") && mission.ValidID(parts[1]) {
			expected = append(expected, parts[1])
		}
	}
	load := func() ([]contextpack.Input, map[string]string, error) {
		inputs, discovery, e := x.load(task, expected)
		if e == nil && x.summary {
			b, err := json.Marshal(summary)
			if err != nil {
				return nil, nil, err
			}
			inputs = append(inputs, contextpack.Input{ID: store.SessionSummaryInput, Body: string(b)})
		}
		if e != nil || x.project == "" {
			return inputs, discovery, e
		}
		// Scoped note references stay in Sources, so budget omissions never
		// re-enter through a derived graph and launch rechecks every note.
		g, e := projectGraph(st, id, x.project, nil, nil)
		if e != nil {
			return nil, nil, e
		}
		b, e := json.Marshal(g)
		return append(inputs, contextpack.Input{ID: "mishkan-graph", Body: string(b)}), discovery, e
	}
	var discovery map[string]string
	o.Inputs, discovery, err = load()
	if err != nil {
		return empty, &codedError{code: ExitBlocked, kind: "context_input", err: contextpack.ErrRequired}
	}
	// A request with zero matched skills adds no reporting instructions.
	x.reports = slices.ContainsFunc(o.Inputs, func(in contextpack.Input) bool { return in.ID == store.SkillReportInput })
	if x.history != "" || x.workload != "" || x.basis != "" {
		o.History, err = x.readHistory(ctx, st, o.Scope)
		if err != nil {
			return empty, &codedError{code: ExitBlocked, kind: "context_history", err: contextpack.ErrHistory}
		}
	}
	selection := notes
	if x.summary {
		// A required note always retains its full text. Only suppress exact
		// versions already represented by excerpts, never fresh corrections.
		covered := map[string]bool{}
		for _, excerpt := range summary.Excerpts {
			covered[excerpt.Digest] = true
		}
		selection = slices.DeleteFunc(slices.Clone(notes), func(n store.Note) bool { return covered[n.Digest] && !slices.Contains(o.Require, n.ID) })
	}
	result, err := a.contextCache.Compile(m, selection, o)
	switch {
	case errors.Is(err, contextpack.ErrBudget):
		return empty, &codedError{code: ExitBlocked, kind: "context_budget", err: err}
	case errors.Is(err, contextpack.ErrRequired):
		return empty, &codedError{code: ExitBlocked, kind: "context_source", err: err}
	case err != nil:
		return empty, usagef("context: %v", err)
	}
	// A note correction, sharing change, or mission transition can invalidate
	// a snapshot while its alternative representations are being constructed.
	latest, err := st.SearchNotes(ctx, o.Scope, query)
	if err != nil {
		return empty, storeError(err)
	}
	current, err := st.LoadMission(ctx, id)
	if err != nil {
		return empty, storeError(err)
	}
	if o.History != nil {
		history, e := x.readHistory(ctx, st, o.Scope)
		if e != nil || !reflect.DeepEqual(history, o.History) {
			return empty, storeError(store.ErrStaleRevision)
		}
	}
	if x.summary {
		again, e := st.SummarizeNative(ctx, o.Scope, query, id)
		if e != nil || !reflect.DeepEqual(again, summary) {
			return empty, storeError(store.ErrStaleRevision)
		}
	}
	again, reasons, loadErr := load()
	if loadErr != nil || !reflect.DeepEqual(reasons, discovery) || !reflect.DeepEqual(again, o.Inputs) || !reflect.DeepEqual(notes, latest) || current.Revision != m.Revision {
		return empty, storeError(store.ErrStaleRevision)
	}
	result.SkillDiscovery = discovery
	return result, nil
}

type contextRequest struct {
	extra         enrichment
	digest, query string
	options       contextpack.Options
	require       stringList
}

func contextFlags(fs *flag.FlagSet) *contextRequest {
	r := &contextRequest{}
	r.extra.flags(fs, "context-")
	fs.StringVar(&r.digest, "context-digest", "", "reviewed prompt digest")
	fs.StringVar(&r.query, "context-query", "", "required search terms")
	fs.StringVar(&r.options.Scope, "context-scope", "", "authorized scope")
	fs.StringVar(&r.options.Format, "context-format", "auto", "rendering mode")
	fs.StringVar(&r.options.Prefer, "context-prefer", "", "preferred auto rendering")
	fs.IntVar(&r.options.Budget, "context-max-bytes", 16384, "prompt byte budget")
	fs.Var(&r.require, "context-require-note", "required note identifier")
	return r
}
func (r *contextRequest) validate(fs *flag.FlagSet, host, prompt, file string) error {
	used := false
	fs.Visit(func(f *flag.Flag) {
		if strings.HasPrefix(f.Name, "context-") {
			used = true
		}
	})
	if !used {
		return nil
	}
	r.options.Require = r.require
	if (host != "codex" && host != "claude" && host != "claude-code") || r.digest == "" || strings.TrimSpace(r.query) == "" || r.options.Scope == "" || r.options.Budget < 1 || r.options.Budget > maxNativePromptBytes || prompt != "" || file != "" {
		return usagef("compiled native launch requires scope, query, reviewed digest and a valid budget without a separate prompt")
	}
	return nil
}

func (x enrichment) readHistory(ctx context.Context, st store.Store, scope string) (*contextpack.History, error) {
	if x.history != "sqlite:start" && x.history != "sqlite:resume" {
		return contextpack.ReadHistory(x.history, x.workload, x.basis)
	}
	selection := store.EconomicContext{Scope: scope, Resume: x.history == "sqlite:resume", Summary: x.summary, Reports: x.reports}
	samples, e := st.EconomicEvidence(ctx, x.workload, x.tokens.Model, x.basis, selection)
	if e != nil {
		return nil, e
	}
	h := &contextpack.History{Workload: x.workload, Basis: x.basis}
	for _, v := range samples {
		h.Rows = append(h.Rows, contextpack.Observation{ID: v.RunID, Model: x.tokens.Model, Workload: x.workload, Basis: x.basis, Format: v.Format, Mode: selection.Mode(), USD: float64(v.Cost) / 1e9, Verified: v.Verified})
	}
	return h, nil
}
