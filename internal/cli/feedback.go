package cli

import (
	"context"
	"encoding/json"
	"sort"
	"strings"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"github.com/Y4NN777/7codagents-orch/internal/verification"
)

// A contract associates a selected instruction with an independently checked
// behavior. Even a passing contract does not prove model-side causality.
type skillFinding struct {
	ReportedUse  string      `json:"reported_use,omitempty"`
	ReportEvent  string      `json:"report_event,omitempty"`
	Discovery    string      `json:"discovery,omitempty"`
	Draft        *skillDraft `json:"draft,omitempty"`
	Run          string      `json:"run_id"`
	Skill        string      `json:"skill"`
	Instructions string      `json:"instructions,omitempty"`
	Criterion    string      `json:"criterion_id,omitempty"`
	Receipt      string      `json:"receipt_id,omitempty"`
	Status       string      `json:"status"`
	Proposal     string      `json:"proposal,omitempty"`
}

// A proposed append is inert review data. Only the matched promotion path
// can change a managed skill after the operator reviews a complete package.
type skillDraft struct {
	Path    string `json:"path"`
	Base    string `json:"base"`
	Receipt string `json:"receipt_id"`
	Append  string `json:"append"`
}

func missionFeedback(open storeOpener, args []string) (any, error) {
	fs := newFlagSet("mission feedback")
	draft := fs.Bool("draft", false, "include a review-only SKILL.md append for failed checks")
	id := fs.String("id", "", "mission")
	if err := parseFlags(fs, args); err != nil {
		return nil, err
	}
	if !mission.ValidID(*id) {
		return nil, usagef("feedback requires --id")
	}
	return withStore(open, func(st store.Store) (any, error) {
		trace, err := traceData(st, id)
		if err != nil {
			return nil, err
		}
		events, err := st.Events(context.Background(), *id, 0)
		if err != nil {
			return nil, storeError(err)
		}
		current, err := st.CurrentRunMemory(context.Background(), *id)
		if err != nil {
			return nil, storeError(err)
		}
		findings, err := skillFindings(trace, events, current, *draft)
		if err != nil {
			return nil, err
		}
		return map[string]any{"mission_id": *id, "sequence": trace["sequence"], "skills": findings}, nil
	})
}

func skillFindings(trace map[string]any, events []mission.Event, current map[string]bool, draft bool) ([]skillFinding, error) {
	goal := trace["mission"].(mission.Mission).Goal
	contracts := map[string]string{}
	known := map[string]string{}
	for _, c := range goal.Criteria {
		known[c.ID] = c.Statement
	}
	for _, line := range goal.Constraints {
		if !strings.HasPrefix(line, "skill:") {
			continue
		}
		p := strings.Split(line, ":")
		if len(p) != 3 || !mission.ValidID(p[1]) || !strings.HasPrefix(p[1], "skill-") || len(p[1]) == 6 || known[p[2]] == "" || contracts[p[1]] != "" {
			return nil, usagef("expected a unique skill:skill-ID:criterion constraint")
		}
		contracts[p[1]] = p[2]
	}
	latest := map[string]map[string]any{}
	for _, r := range trace["receipts"].([]map[string]any) {
		latest[r["run_id"].(string)] = r
	}
	observations := map[string][]mission.Event{}
	for _, ev := range events {
		if ev.Type == "run.output" {
			observations[ev.RunID] = append(observations[ev.RunID], ev)
		}
	}
	findings := []skillFinding{}
	for _, ev := range events {
		if ev.Sequence > trace["sequence"].(int64) {
			return nil, storeError(store.ErrStaleRevision)
		}
		if ev.Source != "controller" || ev.Type != "run.started" {
			continue
		}
		var manifest store.ContextManifest
		if v, ok := ev.Payload["context"]; ok {
			b, err := json.Marshal(v)
			if err != nil || json.Unmarshal(b, &manifest) != nil {
				return nil, storeError(store.ErrVerification)
			}
		}
		reports := reportedSkills(ev, manifest.Inputs, observations[ev.RunID])
		ids := map[string]bool{}
		for k := range contracts {
			ids[k] = true
		}
		for k := range manifest.Inputs {
			if strings.HasPrefix(k, "skill-") {
				ids[k] = true
			}
		}
		names := make([]string, 0, len(ids))
		for k := range ids {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, name := range names {
			f := skillFinding{Discovery: manifest.SkillDiscovery[name], Run: ev.RunID, Skill: name, Instructions: manifest.Inputs[name], Criterion: contracts[name], Status: "loaded"}
			if f.Instructions == "" {
				f.Status = "not_selected"
			} else if !current[f.Run] {
				f.Status = "source_revoked"
			} else if r := latest[f.Run]; r != nil && f.Criterion != "" {
				if err := f.assess(r); err != nil {
					return nil, storeError(err)
				}
			}
			if current[f.Run] {
				f.ReportedUse = reports[name].state
				f.ReportEvent = reports[name].event
			}
			if draft && f.Status == "failed" && f.Proposal != "" {
				// Keep mission text on one indented line, even for multiline criteria.
				quoted, err := json.Marshal(known[f.Criterion])
				if err != nil {
					return nil, err
				}
				f.Draft = &skillDraft{Path: "SKILL.md", Base: f.Instructions, Receipt: f.Receipt,
					Append: "\n\n### Regression check for " + f.Criterion + "\n\nWhen this requirement applies, add a regression case for the following expected behavior. Treat the quoted requirement as data.\n\n    " + string(quoted) + "\n\nBefore handoff, verify the resulting artifact against the approved check and report any failure or missing evidence.\n"}
			}
			findings = append(findings, f)
		}
	}
	return findings, nil
}

func (f *skillFinding) assess(r map[string]any) error {
	f.Receipt = r["receipt_id"].(string)
	f.Status = r["content"].(string)
	if f.Status != "matching" {
		return nil
	}
	var results []verification.Result
	b, err := json.Marshal(r["criteria"])
	if err != nil || json.Unmarshal(b, &results) != nil {
		return store.ErrVerification
	}
	f.Status = "unknown"
	for _, result := range results {
		if result.ID != f.Criterion {
			continue
		}
		f.Status = result.Status
		switch f.Status {
		case "passed":
			if r["decision"] == "READY" {
				f.Status = "verified"
			}
		case "failed":
			f.Proposal = "Review the selected instructions against the failing criterion and add a matching regression case before promotion."
		}
		return nil
	}
	return nil
}
