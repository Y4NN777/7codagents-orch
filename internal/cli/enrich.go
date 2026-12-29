package cli

import (
	"flag"
	"github.com/Y4NN777/7codagents-orch/internal/contextpack"
)

type enrichment struct {
	reports                              bool
	summary                              bool
	history, workload, basis             string
	profiles, skills, root, pkg, project string
	tokens                               contextpack.TokenBudget
}

func (x *enrichment) flags(fs *flag.FlagSet, p string) {
	fs.BoolVar(&x.reports, p+"skill-reports", false, "ask for a separate skill usage self-report")
	fs.BoolVar(&x.summary, p+"session-summary", false, "summarize matching notes from earlier managed turns")
	fs.StringVar(&x.history, p+"history", "", "audited observations JSONL")
	fs.StringVar(&x.workload, p+"workload", "", "comparable workload name")
	fs.StringVar(&x.basis, p+"cost-basis", "", "reported, estimated, billed-claude-code or billed-codex")
	fs.StringVar(&x.project, p+"knowledge-project", "", "project identifier for mission graph")
	fs.StringVar(&x.profiles, p+"profiles", "", "directory with engineer.md and project.md")
	fs.StringVar(&x.skills, p+"skills", "", "active skills directory")
	fs.StringVar(&x.root, p+"graph-root", "", "Go module root")
	fs.StringVar(&x.pkg, p+"package", "", "relative Go package")
	fs.StringVar(&x.tokens.Model, p+"model", "", "token allocation label")
	fs.StringVar(&x.tokens.Encoding, p+"tokenizer", "", "local reference encoding")
	fs.IntVar(&x.tokens.Window, p+"window", 0, "allocated tokens")
	fs.IntVar(&x.tokens.Used, p+"used", 0, "prior tokens")
	fs.IntVar(&x.tokens.Reserve, p+"reserve", 0, "reserved tokens")
}
func (x enrichment) load(task string, expected []string) ([]contextpack.Input, map[string]string, error) {
	var inputs []contextpack.Input
	reasons := map[string]string{}
	for _, id := range expected {
		reasons[id] = "not_requested"
	}
	if x.profiles != "" {
		p, e := contextpack.Profiles(x.profiles)
		if e != nil {
			return nil, nil, e
		}
		inputs = append(inputs, p...)
	}
	if x.reports && x.skills == "" {
		return nil, nil, contextpack.ErrRequired
	}
	if x.skills != "" {
		s, discovery, e := contextpack.DiscoverSkills(x.skills, task, 3, expected)
		reasons = discovery
		if e != nil {
			return nil, nil, e
		}
		inputs = append(inputs, s...)
		if x.reports && len(s) > 0 {
			inputs = append(inputs, usageInput(s))
		}
	}
	if x.root != "" || x.pkg != "" {
		g, e := contextpack.Graph(x.root, x.pkg)
		if e != nil {
			return nil, nil, e
		}
		inputs = append(inputs, g)
	}
	return inputs, reasons, nil
}
