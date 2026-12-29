package cli

import (
	"fmt"
	"sort"
	"strings"

	"github.com/Y4NN777/7codagents-orch/internal/contextpack"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

const reportInput = store.SkillReportInput

type skillReport struct {
	state, event string
}

func reportLine(ids []string, inputs, states map[string]string) string {
	var b strings.Builder
	b.WriteString("orch-skills/v1")
	for _, id := range ids {
		state := states[id]
		if state == "" {
			state = "?"
		}
		fmt.Fprintf(&b, " %s@%s=%s", id, inputs[id], state)
	}
	return b.String()
}

func reportSpec(inputs map[string]string) ([]string, string) {
	var ids []string
	for id := range inputs {
		if strings.HasPrefix(id, "skill-") {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids, "Report instruction use in one separate assistant message. Replace each ? with used, skipped or unknown. Preserve every other byte. This is a self-report only.\n" + reportLine(ids, inputs, nil)
}

func usageInput(skills []contextpack.Input) contextpack.Input {
	digests := map[string]string{}
	for _, s := range skills {
		digests[s.ID] = textDigest(s.Body)
	}
	_, body := reportSpec(digests)
	return contextpack.Input{ID: reportInput, Body: body}
}

// Match only the bounded vocabulary of the reviewed prompt. The adapters
// already retain message digests. Never request raw output for attribution.
func reportedSkills(start mission.Event, inputs map[string]string, observations []mission.Event) map[string]skillReport {
	source := ""
	switch start.Payload["host"] {
	case "codex":
		source = "host.codex"
	case "claude-code":
		source = "host.claude"
	default:
		return nil
	}
	ids, body := reportSpec(inputs)
	if len(ids) == 0 || len(ids) > 3 || inputs[reportInput] != textDigest(body) {
		return nil
	}
	type marker struct {
		bytes  int
		digest string
	}
	possible := map[marker]map[string]string{}
	options := []string{"used", "skipped", "unknown"}
	count := 1
	for range ids {
		count *= len(options)
	}
	for n := range count {
		states := map[string]string{}
		k := n
		for _, id := range ids {
			states[id] = options[k%len(options)]
			k /= len(options)
		}
		line := reportLine(ids, inputs, states)
		possible[marker{len(line), strings.TrimPrefix(textDigest(line), "sha256:")}] = states
	}
	reports := map[string]skillReport{}
	for _, e := range observations {
		if e.Source != source || e.Type != "run.output" || e.Payload["stream"] != "assistant" || e.MissionID != start.MissionID || e.RunID != start.RunID || e.Attempt != start.Attempt || e.Sequence <= start.Sequence {
			continue
		}
		digest, _ := e.Payload["text_sha256"].(string)
		size, _ := e.Payload["text_bytes"].(float64)
		if size <= 0 || size > 1024 || size != float64(int(size)) {
			continue
		}
		for id, state := range possible[marker{int(size), digest}] {
			old, ok := reports[id]
			if !ok {
				reports[id] = skillReport{state, e.EventID}
			} else if old.state != state {
				reports[id] = skillReport{state: "conflicting"}
			}
		}
	}
	return reports
}
