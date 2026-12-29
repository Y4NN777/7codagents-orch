package contextpack

import (
	"encoding/json"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"strings"
	"testing"
)

func sample() Document {
	return Document{Mission: "M", Revision: 2, Scope: "project", Goal: mission.Goal{Statement: "Fix routing", Constraints: []string{"never deploy", "retain α"}, Criteria: []mission.Criterion{{ID: "C1", Statement: "tests pass", Mandatory: true}}}, Notes: []Row{{ID: "N", Mission: "M", Revision: 1, Body: "x, \"1\"\n# fake\n\tend\\here"}}}
}
func TestRender(t *testing.T) {
	d := sample()
	for _, f := range []string{"json", "toon", "markdown"} {
		s, err := render(d, f)
		if err != nil || !strings.Contains(s, "never deploy") || !strings.Contains(s, "tests pass") || !strings.Contains(s, "retain α") || strings.Contains(s, "\n# fake") || !strings.Contains(s, "untrusted") {
			t.Fatal(f, s, err)
		}
		if f == "json" && !json.Valid([]byte(s)) {
			t.Fatal(s)
		}
		if f == "toon" && (!strings.Contains(s, "untrusted_notes[1]{mission,id,revision,body}:") || !strings.Contains(s, `"x, \"1\"\n# fake\n\tend\\here"`)) {
			t.Fatal(s)
		}
	}
	d.Notes[0].Body = "one\x00two"
	if _, err := render(d, "toon"); err == nil {
		t.Fatal("unrepresentable input")
	}
	if _, err := render(d, "xml"); err == nil {
		t.Fatal("unknown renderer")
	}
}
