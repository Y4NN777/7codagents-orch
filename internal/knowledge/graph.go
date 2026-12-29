// Package knowledge builds disposable, scoped projections over verified
// controller records. Callers must retrieve authorized notes on every query.
package knowledge

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

var ErrGraph = errors.New("invalid knowledge scope, relationship or query")

type Node struct {
	ID, Kind string
	Digest   string `json:",omitempty"`
	Status   string `json:",omitempty"`
}
type Edge struct{ From, Relation, To string }
type Graph struct {
	Project, Mission string
	Revision         int64
	Nodes            []Node
	Edges            []Edge
}
type SkillObservation struct {
	Skill, Status, Report, Event, Receipt, Criterion string
}
type Run struct {
	Observations       []SkillObservation
	Selected           []store.SessionMatch
	Session, Previous  string
	ID, Task, Revision string
	Skills             map[string]string
}
type Receipt struct {
	ID, Run, Digest, Content, Decision string
	Results                            []Check
}
type Check struct {
	ID     string `json:"criterion_id"`
	Status string `json:"status"`
}

func Project(project string, m mission.Mission, tasks []mission.Task, deps []mission.Dependency, notes []store.Note, runs []Run, receipts []Receipt) (Graph, error) {
	if !mission.ValidID(project) || !mission.ValidID(m.ID) {
		return Graph{}, ErrGraph
	}
	g := Graph{Project: project, Mission: m.ID, Revision: m.Revision}
	index := map[string]Node{}
	var problem error
	add := func(kind, id, digest, status string) string {
		k := kind + ":" + id
		n := Node{k, kind, digest, status}
		if old, ok := index[k]; ok && old != n || id == "" {
			problem = ErrGraph
		}
		index[k] = n
		return k
	}
	link := func(a, r, b string) { g.Edges = append(g.Edges, Edge{a, r, b}) }
	root := add("Mission", m.ID, "", string(m.State))
	link(add("Project", project, "", ""), "contains", root)
	for _, c := range m.Goal.Criteria {
		link(root, "requires", add("Criterion", c.ID, "", ""))
	}
	for _, t := range tasks {
		link(root, "contains", add("Task", t.ID, t.ContractDigest, t.State))
	}
	for _, d := range deps {
		link("Task:"+d.TaskID, "dependsOn", "Task:"+d.PrerequisiteID)
	}
	knowledge := func(scope, id string, revision int64, digest string) string {
		key := fmt.Sprintf("%s:%s:%d@%s", scope, id, revision, digest)
		return add("Knowledge", key, digest, "untrusted")
	}
	for _, n := range notes {
		if n.Stale || n.Mission != m.ID || n.SourceRevision != m.Revision {
			continue
		}
		if n.Digest == "" || n.ID == "" {
			return Graph{}, ErrGraph
		}
		link(root, "references", knowledge(n.Scope, n.ID, n.Revision, n.Digest))
	}
	latest := map[string]Receipt{}
	for _, receipt := range receipts {
		latest[receipt.Run] = receipt
	}
	for _, r := range runs {
		run := add("Run", r.ID, "", "")
		for _, hit := range r.Selected {
			if hit.Mission != m.ID || hit.Run != r.ID || hit.Digest == "" || hit.Note == "" || hit.Revision < 1 {
				return Graph{}, ErrGraph
			}
			link(run, "uses", knowledge(hit.Scope, hit.Note, hit.Revision, hit.Digest))
		}
		if r.Session != "" {
			link(run, "inSession", add("Session", r.Session, "", ""))
			if r.Previous != "" {
				link(run, "resumes", "Run:"+r.Previous)
			}
		}
		if r.Task != "" {
			link("Task:"+r.Task, "executedBy", run)
		} else {
			link(root, "hasRun", run)
		}
		if r.Revision != "" {
			link(run, "uses", add("RepositoryRevision", r.Revision, "", ""))
		}
		for id, digest := range r.Skills {
			if strings.HasPrefix(id, "skill-") && digest != "" {
				link(run, "uses", add("SkillVersion", id+"@"+digest, digest, "selected"))
			}
		}
		for _, o := range r.Observations {
			digest := r.Skills[o.Skill]
			if digest == "" || !strings.HasPrefix(o.Skill, "skill-") || o.Status == "" {
				return Graph{}, ErrGraph
			}
			key := r.ID + "/" + o.Skill
			observation := add("SkillObservation", key, "", o.Status)
			link(observation, "observedIn", run)
			link(observation, "forSkill", "SkillVersion:"+o.Skill+"@"+digest)
			if o.Report != "" {
				switch o.Report {
				case "conflicting":
					if o.Event != "" {
						return Graph{}, ErrGraph
					}
				case "used", "skipped", "unknown":
					if o.Event == "" {
						return Graph{}, ErrGraph
					}
				default:
					return Graph{}, ErrGraph
				}
				reportID := key
				if o.Event != "" {
					reportID = o.Event + "/" + o.Skill
				}
				link(observation, "reportedBy", add("SkillReport", reportID, "", o.Report))
			}
			if o.Receipt != "" {
				v := latest[r.ID]
				if v.ID != o.Receipt || v.Content != "matching" || o.Criterion == "" {
					return Graph{}, ErrGraph
				}
				valid := false
				for _, result := range v.Results {
					if result.ID != o.Criterion {
						continue
					}
					status := result.Status
					if status == "passed" && v.Decision == "READY" {
						status = "verified"
					}
					valid = status == o.Status
				}
				if !valid {
					return Graph{}, ErrGraph
				}
				link(observation, "checkedBy", "Evidence:"+o.Receipt+"/"+o.Criterion)
			} else if o.Status == "verified" || o.Status == "passed" || o.Status == "failed" {
				return Graph{}, ErrGraph
			}
		}

	}
	for _, r := range receipts {
		if r.Digest == "" || r.ID == "" || r.Decision == "" {
			return Graph{}, ErrGraph
		}
		artifact := add("ArtifactVersion", r.Run+"@"+r.Digest, r.Digest, r.Content)
		link("Run:"+r.Run, "produces", artifact)
		v := add("Verification", r.ID, "", "")
		link(v, "uses", artifact)
		link(add("Decision", r.ID, "", r.Decision), "basedOn", v)
		for _, c := range r.Results {
			evidence := add("Evidence", r.ID+"/"+c.ID, "", c.Status)
			link(evidence, "generatedBy", v)
			link(evidence, "addresses", "Criterion:"+c.ID)
		}
	}
	if problem != nil {
		return Graph{}, problem
	}
	for _, n := range index {
		g.Nodes = append(g.Nodes, n)
	}
	sort.Slice(g.Nodes, func(i, j int) bool { return g.Nodes[i].ID < g.Nodes[j].ID })
	for _, e := range g.Edges {
		if index[e.From].ID == "" || index[e.To].ID == "" {
			return Graph{}, ErrGraph
		}
	}
	sort.Slice(g.Edges, func(i, j int) bool {
		a, b := g.Edges[i], g.Edges[j]
		if a.From != b.From {
			return a.From < b.From
		}
		if a.Relation != b.Relation {
			return a.Relation < b.Relation
		}
		return a.To < b.To
	})
	return g, nil
}

// Around returns an induced subgraph at bounded undirected distance.
func (g Graph) Around(start string, depth int) (Graph, error) {
	if depth < 0 || depth > 8 {
		return Graph{}, ErrGraph
	}
	// Legacy reference queries omitted the digest. Resolve only a unique
	// visible version, never an arbitrary match across different digests.
	if strings.HasPrefix(start, "Knowledge:") && !strings.Contains(start, "@") {
		var resolved string
		for _, n := range g.Nodes {
			if n.Kind == "Knowledge" && strings.HasPrefix(n.ID, start+"@") {
				if resolved != "" {
					return Graph{}, ErrGraph
				}
				resolved = n.ID
			}
		}
		if resolved != "" {
			start = resolved
		}
	}
	found := map[string]bool{start: true}
	frontier := found
	for i := 0; i < depth; i++ {
		next := map[string]bool{}
		for _, e := range g.Edges {
			if frontier[e.From] && !found[e.To] {
				next[e.To] = true
			}
			if frontier[e.To] && !found[e.From] {
				next[e.From] = true
			}
		}
		for k := range next {
			found[k] = true
		}
		frontier = next
	}
	out := Graph{Mission: g.Mission, Project: g.Project, Revision: g.Revision}
	for _, n := range g.Nodes {
		if found[n.ID] {
			out.Nodes = append(out.Nodes, n)
		}
	}
	if len(out.Nodes) == 0 {
		return Graph{}, ErrGraph
	}
	for _, e := range g.Edges {
		if found[e.From] && found[e.To] {
			out.Edges = append(out.Edges, e)
		}
	}
	return out, nil
}

func (g Graph) Turtle() string {
	var b strings.Builder
	b.WriteString("@prefix mishkan: <https://mishkan.dev/ontology#> .\n@prefix orch: <urn:7codagents-orch:ontology:> .\n@prefix prov: <http://www.w3.org/ns/prov#> .\n")
	iri := func(id string) string {
		return "<urn:7codagents-orch:graph:" + g.Project + ":" + g.Mission + ":" + url.PathEscape(id) + ">"
	}
	literal := func(v string) string { data, _ := json.Marshal(v); return string(data) }
	for _, n := range g.Nodes {
		kind := "orch:" + n.Kind
		switch n.Kind {
		case "Project", "Task", "Decision":
			kind = "mishkan:" + n.Kind
		case "Run", "Verification":
			kind += ", prov:Activity"
		case "Evidence", "ArtifactVersion", "SkillObservation", "SkillReport":
			kind += ", prov:Entity"
		}
		fmt.Fprintf(&b, "%s a %s ; orch:revision %d", iri(n.ID), kind, g.Revision)
		if n.Digest != "" {
			fmt.Fprintf(&b, " ; orch:digest %s", literal(n.Digest))
		}
		if n.Status != "" {
			fmt.Fprintf(&b, " ; orch:status %s", literal(n.Status))
		}
		b.WriteString(" .\n")
	}
	for _, e := range g.Edges {
		fmt.Fprintf(&b, "%s orch:%s %s .\n", iri(e.From), e.Relation, iri(e.To))
	}
	return b.String()
}
