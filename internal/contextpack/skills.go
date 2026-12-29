package contextpack

import (
	"github.com/Y4NN777/7codagents-orch/internal/skill"
	"sort"
	"strings"
	"unicode"
)

func terms(text string) map[string]bool {
	set := map[string]bool{}
	for _, term := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if len(term) >= 3 {
			set[term] = true
		}
	}
	return set
}

// Skills ranks active catalogue entries by distinct matching words. Inspect
// only the selected packages and include their instructions as untrusted data.
func Skills(root, task string, limit int) ([]Input, error) {
	inputs, _, err := DiscoverSkills(root, task, limit, nil)
	return inputs, err
}

// DiscoverSkills explains only declared IDs and selected inputs. Never
// export the rest of the catalogue or inspect unselected instructions.
func DiscoverSkills(root, task string, limit int, expected []string) ([]Input, map[string]string, error) {
	reasons := map[string]string{}
	for _, id := range expected {
		reasons[id] = "missing"
	}
	if limit < 1 || limit > 8 || root == "" {
		return nil, nil, ErrRequired
	}
	entries, e := skill.Search([]string{"project=" + root}, "")
	if e != nil {
		return nil, nil, e
	}
	words := terms(task)
	type hit struct {
		entry skill.Entry
		score int
	}
	var hits []hit
	for _, entry := range entries {
		id := SkillInputID(entry.Name)
		_, declared := reasons[id]
		if declared {
			reasons[id] = "no_match"
		}
		score := 0
		for word := range terms(entry.Description + " " + entry.Category + " " + strings.Join(entry.Tags, " ")) {
			if words[word] {
				score++
			}
		}
		for word := range terms(entry.Name) {
			if words[word] {
				score += 3
			}
		}
		if score > 0 {
			if declared {
				reasons[id] = "rank_limit"
			}
			hits = append(hits, hit{entry, score})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	var inputs []Input
	for _, h := range hits[:min(limit, len(hits))] {
		p, e := skill.Inspect(h.entry.Path)
		if e != nil {
			return nil, nil, e
		}
		body := p.Instructions()
		if len(body) > 16384 {
			return nil, nil, ErrBudget
		}
		id := SkillInputID(p.Name)
		reasons[id] = "selected"
		inputs = append(inputs, Input{id, body})
	}
	return inputs, reasons, nil
}

// SkillInputID is the stable context key, including for long package names.
func SkillInputID(name string) string {
	id := "skill-" + name
	if len(id) > 64 {
		return "skill-" + hash(name)[7:39]
	}
	return id
}
