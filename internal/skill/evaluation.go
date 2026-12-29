package skill

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"strings"
	"unicode/utf8"
)

type Suite struct {
	Version string `json:"schema_version"`
	Cases   []Case `json:"cases"`
}
type Case struct {
	Resource string `json:"resource"`
	Input    string `json:"input"`
	Expected string `json:"expected"`
}
type Trial struct {
	Case     int    `json:"case"`
	Arm      string `json:"arm"`
	Usage    string `json:"usage"`
	Failure  string `json:"failure,omitempty"`
	Verified bool   `json:"verified"`
}
type Evaluation struct {
	Engine      string  `json:"engine"`
	Suite       string  `json:"suite_digest"`
	Previous    string  `json:"previous_digest"`
	Candidate   string  `json:"candidate_digest"`
	Trials      []Trial `json:"trials"`
	Regressions int     `json:"regressions"`
	Gains       int     `json:"gains"`
	Eligible    bool    `json:"eligible_for_review"`
}

// Evaluate exercises a deterministic reference-template consumer. It never
// executes a package or infers model use from discovery. Keep inputs, paths
// and generated outputs out of exported traces.
func Evaluate(previous, candidate string, s Suite) (Evaluation, error) {
	if s.Version != "1" || len(s.Cases) == 0 || len(s.Cases) > 128 {
		return Evaluation{}, ErrInvalid
	}
	old, err := Inspect(previous)
	if err != nil {
		return Evaluation{}, err
	}
	next, err := Inspect(candidate)
	if err != nil {
		return Evaluation{}, err
	}
	if old.Name != next.Name || old.Digest == next.Digest {
		return Evaluation{}, ErrInvalid
	}
	return comparePackages(old, next, s)
}

func comparePackages(old, next Package, s Suite) (Evaluation, error) {
	if s.Version != "1" || len(s.Cases) == 0 || len(s.Cases) > 128 {
		return Evaluation{}, ErrInvalid
	}
	payload, err := json.Marshal(s)
	if err != nil {
		return Evaluation{}, err
	}
	report := Evaluation{Engine: "reference-template/v1", Suite: fmt.Sprintf("sha256:%x", sha256.Sum256(payload)), Previous: old.Digest, Candidate: next.Digest}
	all := true
	for i, c := range s.Cases {
		if !fs.ValidPath(c.Resource) || !strings.HasPrefix(c.Resource, "references/") || len(c.Input) > 65536 || len(c.Expected) > 131072 {
			return Evaluation{}, ErrInvalid
		}
		base := Trial{Case: i + 1, Arm: "baseline", Usage: "skipped", Verified: c.Input == c.Expected}
		if !base.Verified {
			base.Failure = "mismatch"
		}
		before := exercise(i+1, "previous", old, c)
		after := exercise(i+1, "candidate", next, c)
		report.Trials = append(report.Trials, base, before, after)
		if before.Verified && !after.Verified {
			report.Regressions++
		}
		if !before.Verified && after.Verified {
			report.Gains++
		}
		all = all && after.Verified
	}
	report.Eligible = all && report.Gains > 0
	return report, nil
}

func exercise(index int, arm string, p Package, c Case) Trial {
	t := Trial{Case: index, Arm: arm, Usage: "missing", Failure: "resource_missing"}
	for _, f := range p.Files {
		if f.Path != c.Resource {
			continue
		}
		t.Usage, t.Failure = "loaded", "invalid_template"
		if len(f.data) > 65536 || !utf8.Valid(f.data) {
			return t
		}
		const slot = "{{input}}"
		template := string(f.data)
		if strings.Count(template, slot) != 1 {
			return t
		}
		t.Usage, t.Failure = "used", "mismatch"
		if strings.Replace(template, slot, c.Input, 1) == c.Expected {
			t.Verified = true
			t.Failure = ""
		}
		return t
	}
	return t
}
