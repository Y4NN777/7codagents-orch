package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
)

// Audit the ordered, counterbalanced release series without contacting hosts.
func auditLong(in io.Reader, out io.Writer) error {
	d := json.NewDecoder(in)
	d.DisallowUnknownFields()
	stats := map[string]totals{}
	revision := regexp.MustCompile("^[a-f0-9]{40}$")
	for _, provider := range []string{"claude-code", "codex"} {
		formats := []string{"markdown", "toon", "json", "auto"}
		if provider == "codex" {
			formats = []string{"auto", "json", "toon", "markdown"}
		}
		type snapshot struct{ revision, canonical string }
		type rendering struct {
			digest string
			bytes  int
		}
		inputs := map[int]snapshot{}
		renders := map[int]map[string]rendering{}
		for _, format := range formats {
			var v totals
			for i := range columns {
				var t trial
				if err := d.Decode(&t); err != nil {
					return err
				}
				r := t.Long
				if r == nil || t.Chain != nil || t.Provider != provider || t.Arm != format || t.Status != "passed" || t.Results != 1 || t.Decision != "READY" || t.Milliseconds <= 0 || !revision.MatchString(t.Revision) || t.Digest != sum([]byte(expected(i))) {
					return fmt.Errorf("invalid %s/%s stage %d", provider, format, i+1)
				}
				selected := format
				if format == "auto" {
					selected = "toon"
				}
				if r.Stage != i+1 || r.Requested != format || r.Selected != selected || r.Sources != records || !r.Linked || r.Bytes < 1 || r.Bytes > 65536 || !artifactDigest.MatchString(r.Digest) || !artifactDigest.MatchString(r.Canonical) || selected == "json" && r.Digest != r.Canonical {
					return errors.New("invalid release manifest")
				}
				s := snapshot{t.Revision, r.Canonical}
				if prev, ok := inputs[i]; ok && prev != s {
					return errors.New("release inputs differ")
				}
				inputs[i] = s
				if renders[i] == nil {
					renders[i] = map[string]rendering{}
				}
				p := rendering{r.Digest, r.Bytes}
				if prev, ok := renders[i][selected]; ok && prev != p {
					return errors.New("auto and explicit renderings differ")
				}
				renders[i][selected] = p
				if err := v.addLong(t); err != nil {
					return err
				}
			}
			stats[provider+"/"+format] = v
		}
	}
	if d.Decode(new(trial)) != io.EOF {
		return errors.New("trailing release records")
	}
	return json.NewEncoder(out).Encode(stats)
}

func (v *totals) addLong(t trial) error {
	u := t.Tokens
	if u.Input == nil || u.Output == nil || *u.Input < 0 || *u.Output <= 0 {
		return errors.New("invalid usage")
	}
	if t.Provider == "claude-code" {
		if u.Read == nil || u.Created == nil || *u.Read < 0 || *u.Created < 0 || t.ReportedUSD == nil || *t.ReportedUSD <= 0 || *t.ReportedUSD > 0.75 || t.EstimatedUSD != nil {
			return errors.New("invalid reported usage")
		}
		v.USD += *t.ReportedUSD
		v.InputIncludingCache += *u.Read + *u.Created
	} else {
		if u.Cached == nil || *u.Cached < 0 || *u.Cached > *u.Input || t.ReportedUSD != nil || t.EstimatedUSD == nil || *t.EstimatedUSD > 0.75 {
			return errors.New("invalid estimated usage")
		}
		cost := estimate(*u.Input, *u.Cached, *u.Output)
		if cost == nil || math.Abs(*cost-*t.EstimatedUSD) > 1e-10 {
			return errors.New("estimate mismatch")
		}
		v.USD += *cost
	}
	v.InputIncludingCache += *u.Input
	v.Output += *u.Output
	v.Milliseconds += t.Milliseconds
	v.Count++
	return nil
}
