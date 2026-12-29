package cli

import (
	"context"
	"encoding/json"
	graph "github.com/Y4NN777/7codagents-orch/internal/knowledge"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"reflect"
)

func missionGraph(open storeOpener, args []string) (any, error) {
	fs := newFlagSet("mission graph")
	id := fs.String("id", "", "mission")
	project := fs.String("project", "", "project namespace")
	start := fs.String("from", "", "node ID")
	depth := fs.Int("depth", 2, "0 to 8 hops")
	format := fs.String("format", "json", "json or turtle")
	scope := fs.String("scope", "", "optional note scope")
	query := fs.String("query", "", "note search terms")
	if e := parseFlags(fs, args); e != nil {
		return nil, e
	}
	if !mission.ValidID(*project) || !mission.ValidID(*id) || (*format != "json" && *format != "turtle") || (*scope == "") != (*query == "") || *depth < 0 || *depth > 8 {
		return nil, usagef("graph requires valid mission, project and paired scope/query")
	}
	return withStore(open, func(st store.Store) (any, error) {
		var notes []store.Note
		var matches []store.SessionMatch
		var e error
		if *scope != "" {
			matches, e = st.SearchSessions(context.Background(), *scope, *query, *id)
			if e != nil {
				return nil, storeError(e)
			}
			notes, e = st.SearchNotes(context.Background(), *scope, *query)
			if e != nil {
				return nil, storeError(e)
			}
		}
		g, e := projectGraph(st, *id, *project, notes, matches)
		if e != nil {
			return nil, e
		}
		if *scope != "" {
			after, err := st.SearchSessions(context.Background(), *scope, *query, *id)
			if err != nil || !reflect.DeepEqual(matches, after) {
				return nil, storeError(store.ErrStaleRevision)
			}
			latest, err := st.SearchNotes(context.Background(), *scope, *query)
			if err != nil || !reflect.DeepEqual(notes, latest) {
				return nil, storeError(store.ErrStaleRevision)
			}
		}
		if *start != "" {
			g, e = g.Around(*start, *depth)
			if e != nil {
				return nil, usagef("invalid graph query")
			}
		}
		if *format == "turtle" {
			return map[string]any{"turtle": g.Turtle()}, nil
		}
		return g, nil
	})
}
func projectGraph(st store.Store, id, project string, notes []store.Note, matches []store.SessionMatch) (graph.Graph, error) {
	var empty graph.Graph
	trace, e := traceData(st, &id)
	if e != nil {
		return empty, e
	}
	events, e := st.Events(context.Background(), id, 0)
	if e != nil {
		return empty, storeError(e)
	}
	turns, e := st.NativeTurns(context.Background(), id)
	if e != nil {
		return empty, storeError(e)
	}
	byRun := map[string]int{}
	for i, r := range turns {
		if r.Generation != i {
			return empty, graph.ErrGraph
		}
		if r.Session != "" && r.Session == turns[0].Session {
			byRun[r.RunID] = i
		}
	}
	selected := map[string][]store.SessionMatch{}
	for _, match := range matches {
		selected[match.Run] = append(selected[match.Run], match)
	}
	current, err := st.CurrentRunMemory(context.Background(), id)
	if err != nil {
		return empty, storeError(err)
	}
	findings, err := skillFindings(trace, events, current, false)
	if err != nil {
		return empty, err
	}
	observations := map[string][]graph.SkillObservation{}
	for _, f := range findings {
		if f.Instructions == "" || !current[f.Run] {
			continue
		}
		o := graph.SkillObservation{Skill: f.Skill, Status: f.Status, Report: f.ReportedUse, Event: f.ReportEvent}
		switch f.Status {
		case "passed", "verified", "failed":
			o.Receipt = f.Receipt
			o.Criterion = f.Criterion
		}
		observations[f.Run] = append(observations[f.Run], o)
	}
	var runs []graph.Run
	for _, event := range events {
		if event.Sequence > trace["sequence"].(int64) {
			return empty, storeError(store.ErrStaleRevision)
		}
		if event.Source != "controller" || event.Type != "run.started" {
			continue
		}
		r := graph.Run{ID: event.RunID, Selected: selected[event.RunID], Observations: observations[event.RunID]}
		if i, ok := byRun[r.ID]; ok {
			r.Session = turns[0].RunID
			if i > 0 {
				r.Previous = turns[i-1].RunID
			}
		}
		r.Revision, _ = event.Payload["base_revision"].(string)
		if c, ok := event.Payload["context"]; ok && current[r.ID] {
			raw, _ := json.Marshal(c)
			var manifest store.ContextManifest
			if json.Unmarshal(raw, &manifest) != nil {
				return empty, graph.ErrGraph
			}
			r.Skills = manifest.Inputs
		}
		runs = append(runs, r)
	}
	for _, a := range trace["assignments"].([]map[string]any) {
		task, ok := a["task_id"].(string)
		if !ok {
			return empty, graph.ErrGraph
		}
		runs = append(runs, graph.Run{ID: a["run_id"].(string), Task: task})
	}
	var receipts []graph.Receipt
	for _, item := range trace["receipts"].([]map[string]any) {
		r := graph.Receipt{ID: item["receipt_id"].(string), Run: item["run_id"].(string), Content: item["content"].(string)}
		r.Digest, _ = item["artifact"].(map[string]any)["digest"].(string)
		r.Decision, _ = item["decision"].(string)
		data, _ := json.Marshal(item["criteria"])
		if json.Unmarshal(data, &r.Results) != nil {
			return empty, graph.ErrGraph
		}
		receipts = append(receipts, r)
	}
	latest, err := st.CurrentRunMemory(context.Background(), id)
	if err != nil || !reflect.DeepEqual(latest, current) {
		return empty, storeError(store.ErrStaleRevision)
	}
	return graph.Project(project, trace["mission"].(mission.Mission), trace["tasks"].([]mission.Task), trace["dependencies"].([]mission.Dependency), notes, runs, receipts)
}
