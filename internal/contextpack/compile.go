package contextpack

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

const Version = "context/v1"

var (
	ErrRequired = errors.New("required source missing, ambiguous or stale")
	ErrBudget   = errors.New("mandatory context exceeds budget")
)

type Options struct {
	// Resumed distinguishes a full prompt on a native continuation from a launch.
	Resumed               bool
	History               *History
	mode                  string
	Inputs                []Input
	Tokens                TokenBudget
	Scope, Format, Prefer string
	Budget                int
	Require               []string
}
type Source = store.ContextSource

// Choice explains an auto decision without copying candidate text.
type Choice struct {
	Tokens   int    `json:"tokens,omitempty"`
	Format   string `json:"format"`
	Status   string `json:"status"`
	Bytes    int    `json:"bytes"`
	Retained int    `json:"retained"`
}
type Result struct {
	SkillDiscovery map[string]string `json:"skill_discovery,omitempty"`
	Economy        *Estimate         `json:"economy,omitempty"`
	Inputs         map[string]string `json:"inputs,omitempty"`
	Tokens         int               `json:"tokens,omitempty"`
	Encoding       string            `json:"tokenizer,omitempty"`
	Model          string            `json:"model,omitempty"`
	TokenLimit     int               `json:"token_limit,omitempty"`
	Choices        []Choice          `json:"choices,omitempty"`
	Version        string            `json:"renderer_version"`
	Mission        string            `json:"mission_id"`
	Revision       int64             `json:"revision"`
	Scope          string            `json:"scope"`
	Format         string            `json:"format"`
	Text           string            `json:"text"`
	Bytes          int               `json:"bytes"`
	Digest         string            `json:"digest"`
	Canonical      string            `json:"canonical_digest"`
	Sources        []Source          `json:"sources"`
	Omitted        int               `json:"omitted"`
	Reason         string            `json:"reason"`
}
type candidate struct {
	Result
	coverage string
}

func hash(s string) string { return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(s))) }
func valid(f string) bool  { return f == "markdown" || f == "json" || f == "toon" }

// Compile consumes the store's authorized, newest-first search snapshot.
// Authorization for the shared view belongs to the store. No rendered body
// is persisted or reused across principals.
func Compile(m mission.Mission, notes []store.Note, o Options) (Result, error) {
	if o.Budget < 1 || o.Budget > 1<<20 || !valid(o.Format) && o.Format != "auto" || o.Prefer != "" && (!valid(o.Prefer) || o.Format != "auto") || o.Scope != "private" && o.Scope != "project" && o.Scope != "shared" {
		return Result{}, ErrFormat
	}
	if o.History != nil && (o.Tokens.Model == "" || o.History.validate() != nil) {
		return Result{}, ErrHistory
	}
	if o.mode == "" {
		o.mode = (store.EconomicContext{Resume: o.Resumed}).Mode()
		for _, input := range o.Inputs {
			if input.ID == store.SessionSummaryInput {
				o.mode = "summary"
				break
			}
		}
	}
	for _, input := range o.Inputs {
		if input.ID == store.SkillReportInput {
			o.mode += "+reports"
			break
		}
	}
	required := map[string]bool{}
	for _, id := range o.Require {
		required[id] = true
	}
	ranked := make([]store.Note, 0, len(notes))
	found := map[string]int{}
	for _, n := range notes {
		if o.Scope != "shared" && n.Scope != o.Scope {
			return Result{}, ErrRequired
		}
		if n.Stale || n.Mission == m.ID && n.SourceRevision != m.Revision {
			continue
		}
		ranked = append(ranked, n)
		found[n.ID]++
	}
	for id := range required {
		if found[id] != 1 {
			return Result{}, ErrRequired
		}
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		a, b := ranked[i], ranked[j]
		if required[a.ID] != required[b.ID] {
			return required[a.ID]
		}
		return a.Mission == m.ID && b.Mission != m.ID
	})
	seen := map[string]bool{}
	unique := ranked[:0]
	for _, n := range ranked {
		if !required[n.ID] && seen[n.Body] {
			continue
		}
		unique = append(unique, n)
		seen[n.Body] = true
	}
	if valid(o.Format) {
		v, err := fit(m, unique, len(required), o, o.Format)
		return v.Result, err
	}
	var candidates []candidate
	var trace []Choice
	for _, f := range []string{"json", "markdown", "toon"} {
		v, err := fit(m, unique, len(required), o, f)
		choice := Choice{Tokens: v.Tokens, Format: f, Status: "fits", Bytes: v.Bytes, Retained: len(v.Sources)}
		switch {
		case err == nil:
			candidates = append(candidates, v)
		case errors.Is(err, ErrFormat):
			choice.Status = "unsupported"
		case errors.Is(err, ErrBudget):
			choice.Status = "over_budget"
		default:
			return Result{}, err
		}
		trace = append(trace, choice)
	}
	if len(candidates) == 0 {
		return Result{}, ErrBudget
	}
	// Never sacrifice a higher ranked source to obtain a shorter message.
	sort.SliceStable(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if a.coverage != b.coverage {
			return a.coverage > b.coverage
		}
		return a.cost() < b.cost()
	})
	for i := range candidates {
		candidates[i].Choices = trace
	}
	best := candidates[0]
	best.Reason = "smallest at highest ranked coverage"
	if o.History != nil && o.Prefer == "" {
		var chosen *candidate
		for i := range candidates {
			v := &candidates[i]
			if v.coverage != best.coverage || v.Economy == nil {
				continue
			}
			if chosen == nil || v.Economy.PerSuccess < chosen.Economy.PerSuccess {
				chosen = v
			}
		}
		if chosen != nil {
			chosen.Reason = "lowest observed USD per verified success at equal coverage"
			return chosen.Result, nil
		}
	}
	prefer := o.Prefer
	if prefer == "" {
		prefer = "markdown"
		if len(best.Sources) >= 4 {
			prefer = "toon"
		}
	}
	for _, v := range candidates {
		if v.Format == prefer && v.coverage == best.coverage && v.cost()*100 <= best.cost()*115 {
			v.Reason = "preferred representation within 15% of smallest at equal coverage"
			return v.Result, nil
		}
	}
	return best.Result, nil
}

func fit(m mission.Mission, notes []store.Note, required int, o Options, f string) (candidate, error) {
	d := Document{Mission: m.ID, Revision: m.Revision, Scope: o.Scope, Goal: m.Goal, Notes: []Row{}}
	v := candidate{Result: Result{Version: Version, Mission: m.ID, Revision: m.Revision, Scope: o.Scope, Format: f, Sources: []Source{}, Reason: "explicit format"}}
	if len(o.Inputs) > 0 {
		v.Inputs = map[string]string{}
		for _, in := range o.Inputs {
			if !mission.ValidID(in.ID) || in.Body == "" || v.Inputs[in.ID] != "" {
				return candidate{}, ErrRequired
			}
			v.Inputs[in.ID] = hash(in.Body)
			d.Notes = append(d.Notes, Row{Mission: "@context", ID: in.ID, Revision: 1, Body: in.Body})
		}
	}
	for _, n := range notes {
		d.Notes = append(d.Notes, Row{Mission: n.Mission, ID: n.ID, Revision: n.Revision, Body: n.Body})
	}
	count, enc, limit, err := o.Tokens.meter()
	if err != nil {
		return candidate{}, err
	}
	v.Encoding, v.TokenLimit, v.Model = enc, limit, o.Tokens.Model
	fits := func(s string) bool { return len(s) <= o.Budget && (enc == "" || count(s) <= limit) }
	full, err := render(d, f)
	if err != nil {
		return candidate{}, err
	}
	if fits(full) {
		v.Text = full
		v.coverage = strings.Repeat("1", len(notes))
	} else {
		rows := d.Notes[len(o.Inputs):]
		d.Notes = d.Notes[:len(o.Inputs)]
		v.Text, err = render(d, f)
		if err != nil || !fits(v.Text) {
			return candidate{}, ErrBudget
		}
		for i, row := range rows {
			d.Notes = append(d.Notes, row)
			text, err := render(d, f)
			if err != nil {
				return candidate{}, err
			}
			if !fits(text) {
				if i < required {
					return candidate{}, ErrBudget
				}
				d.Notes = d.Notes[:len(d.Notes)-1]
				v.coverage += "0"
				v.Omitted++
				continue
			}
			v.Text = text
			v.coverage += "1"
		}
	}
	for i, n := range notes {
		if v.coverage[i] == '1' {
			v.Sources = append(v.Sources, Source{Scope: n.Scope, ID: n.ID, Revision: n.Revision, Mission: n.Mission, SourceRevision: n.SourceRevision, Digest: n.Digest})
		}
	}
	canonical, err := render(d, "json")
	if err != nil {
		return candidate{}, err
	}
	if o.History != nil {
		v.Economy = o.History.estimate(o.Tokens.Model, f, o.mode)
	}
	v.Tokens = count(v.Text)
	v.Bytes = len(v.Text)
	v.Digest = hash(v.Text)
	v.Canonical = hash(canonical)
	return v, nil
}
