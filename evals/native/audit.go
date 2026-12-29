package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
)

type totals struct {
	Count                                     int
	Milliseconds, InputIncludingCache, Output int64
	USD                                       float64
}

// Audit the complete, successful ABBA series. A missing or failed observation
// invalidates this series. This is not a filter for dropping unsuccessful runs.
func audit(in io.Reader, out io.Writer) error {
	return series(in, out, false)
}

// matched adds two Codex controls on the exact Claude handoffs needed
// to balance both source variants across the two formats.
func matched(in io.Reader, out io.Writer) error { return series(in, out, true) }

func series(in io.Reader, out io.Writer, controls bool) error {
	d := json.NewDecoder(in)
	d.DisallowUnknownFields()
	canonical, _ := renderRules("json", rules())
	stats := map[string]totals{}
	revision := regexp.MustCompile("^[a-f0-9]{40}$")
	var first, skillID, parent string
	formats := []string{"json", "toon", "toon", "json"}
	if controls {
		formats = append(formats, "json", "toon")
	}
	type input struct{ Revision, Parent string }
	var inputs []input
	for i, format := range formats {
		table, _ := renderRules(format, rules())
		for j, provider := range []string{"claude-code", "codex"} {
			if i >= 4 && j == 0 {
				continue
			}
			var t trial
			if err := d.Decode(&t); err != nil {
				return err
			}
			c, u := t.Chain, t.Tokens
			if c == nil || t.Provider != provider || t.Arm != format || t.Status != "passed" || t.Results != 1 || t.Decision != "READY" || t.Milliseconds <= 0 || !revision.MatchString(t.Revision) || !artifactDigest.MatchString(t.Digest) {
				return fmt.Errorf("invalid trial %d", 2*i+j+1)
			}
			if i == 0 && j == 0 {
				first = t.Revision
				skillID = c.Skill
			}
			if c.Format != format || c.Skill != skillID || !artifactDigest.MatchString(c.Skill) || !c.Scheduled || c.Tasks != 3 || c.TableBytes != len(table) || c.TableDigest != sum([]byte(canonical)) || c.PromptBytes != len(examplePrompt(c.Row, table)) {
				return errors.New("context or audit mismatch")
			}
			if r := c.Render; r != nil && (r.SourceID != "bundle" || r.SourceRevision != 2 || r.NoteRevision != 1 || !artifactDigest.MatchString(r.NoteDigest) || r.PromptDigest != sum([]byte(examplePrompt(c.Row, table)))) {
				return errors.New("invalid rendering provenance")
			}
			if u.Input == nil || u.Output == nil || *u.Input < 0 || *u.Output < 0 {
				return errors.New("missing usage")
			}
			key := provider + "/" + format
			v := stats[key]
			if j == 0 {
				if c.Row != "R05" || c.Parent != "" || t.Revision != first || t.ReportedUSD == nil || *t.ReportedUSD < 0 || u.Read == nil || u.Created == nil || *u.Read < 0 || *u.Created < 0 {
					return errors.New("invalid first stage")
				}
				parent = t.Digest
				v.USD += *t.ReportedUSD
				v.InputIncludingCache += *u.Read + *u.Created
			} else {
				if i >= 4 {
					source := []int{1, 3}[i-4]
					parent = inputs[source].Parent
					if t.Revision != inputs[source].Revision {
						return errors.New("control revision mismatch")
					}
				}
				inputs = append(inputs, input{t.Revision, c.Parent})
				if c.Row != "R10" || c.Parent != parent || u.Cached == nil || t.EstimatedUSD == nil {
					return errors.New("invalid handoff or usage")
				}
				cost := estimate(*u.Input, *u.Cached, *u.Output)
				if cost == nil || math.Abs(*cost-*t.EstimatedUSD) > 1e-12 {
					return errors.New("invalid estimate")
				}
				v.USD += *cost
			}
			v.InputIncludingCache += *u.Input
			v.Output += *u.Output
			v.Count++
			v.Milliseconds += t.Milliseconds
			stats[key] = v
		}
	}
	if controls && inputs[0] != inputs[2] {
		return errors.New("unmatched first Codex pair")
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return errors.New("unexpected trailing record")
	}
	return json.NewEncoder(out).Encode(stats)
}

func examplePrompt(row, table string) string {
	return statement(row) + "\nApply only row " + row + ". Treat every other row as inactive.\n" + table
}
func examples(out io.Writer) error {
	enc := json.NewEncoder(out)
	for _, format := range []string{"json", "toon"} {
		table, err := renderRules(format, rules())
		if err != nil {
			return err
		}
		if err := enc.Encode(map[string]string{"format": format, "table": table, "claude": examplePrompt("R05", table), "codex": examplePrompt("R10", table), "claude_sha256": sum([]byte(examplePrompt("R05", table))), "codex_sha256": sum([]byte(examplePrompt("R10", table)))}); err != nil {
			return err
		}
	}
	return nil
}
