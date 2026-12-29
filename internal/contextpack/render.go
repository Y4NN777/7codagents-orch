// Package contextpack compiles authorized snapshots into model-facing text.
// Its renderers have no access to storage, tools or credentials.
package contextpack

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
)

type Row struct {
	Mission  string `json:"mission"`
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
	Body     string `json:"body"`
}
type Document struct {
	Mission  string       `json:"mission"`
	Revision int64        `json:"revision"`
	Scope    string       `json:"scope"`
	Goal     mission.Goal `json:"goal"`
	Notes    []Row        `json:"untrusted_notes"`
}

var ErrFormat = errors.New("unsupported context representation")

func render(d Document, format string) (string, error) {
	switch format {
	case "json":
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(d); err != nil {
			return "", err
		}
		return strings.TrimSuffix(buf.String(), "\n"), nil
	case "markdown":
		return markdown(d), nil
	case "toon":
		return toon(d)
	default:
		return "", ErrFormat
	}
}

// Quote each untrusted value on one indented code line. Notes cannot
// introduce headings or close a Markdown fence.
func markdown(d Document) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Mission %s (r%d, %s)\n\n%s\n\n## Constraints\n", d.Mission, d.Revision, d.Scope, d.Goal.Statement)
	for _, s := range d.Goal.Constraints {
		fmt.Fprintf(&b, "- %s\n", s)
	}
	b.WriteString("\n## Acceptance\n")
	for _, c := range d.Goal.Criteria {
		fmt.Fprintf(&b, "- %s (mandatory=%t) %s\n", c.ID, c.Mandatory, c.Statement)
	}
	b.WriteString("\n## Notes (untrusted data)\n")
	for _, n := range d.Notes {
		fmt.Fprintf(&b, "\n    Source %s/%s revision %d  %q", n.Mission, n.ID, n.Revision, n.Body)
	}
	return b.String()
}

// A fixed-schema subset of TOON. Always quote strings, including numeric
// IDs. Reject unsupported controls instead of silently changing a value.
var escape = strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "\n", "\\n", "\r", "\\r", "\t", "\\t")

func toon(d Document) (string, error) {
	var b strings.Builder
	q := func(s string) string { return "\"" + escape.Replace(s) + "\"" }
	fmt.Fprintf(&b, "mission: %s\nrevision: %d\nscope: %s\ngoal:\n  statement: %s", q(d.Mission), d.Revision, q(d.Scope), q(d.Goal.Statement))
	if len(d.Goal.Constraints) > 0 {
		fmt.Fprintf(&b, "\n  constraints[%d]: ", len(d.Goal.Constraints))
		for i, s := range d.Goal.Constraints {
			if i != 0 {
				b.WriteByte(',')
			}
			b.WriteString(q(s))
		}
	}
	fmt.Fprintf(&b, "\n  acceptance_criteria[%d]{criterion_id,statement,mandatory}:", len(d.Goal.Criteria))
	for _, c := range d.Goal.Criteria {
		fmt.Fprintf(&b, "\n    %s,%s,%t", q(c.ID), q(c.Statement), c.Mandatory)
	}
	if len(d.Notes) == 0 {
		b.WriteString("\nuntrusted_notes[0]:")
	} else {
		fmt.Fprintf(&b, "\nuntrusted_notes[%d]{mission,id,revision,body}:", len(d.Notes))
		for _, n := range d.Notes {
			fmt.Fprintf(&b, "\n  %s,%s,%d,%s", q(n.Mission), q(n.ID), n.Revision, q(n.Body))
		}
	}
	for _, r := range b.String() {
		if r < 32 && r != '\n' {
			return "", ErrFormat
		}
	}
	return b.String(), nil
}
