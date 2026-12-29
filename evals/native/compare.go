package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
)

var artifactDigest = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

type armStats struct {
	Passed             int
	MeanMilliseconds   float64
	USD, USDPerSuccess *float64
}
type comparison struct {
	Provider, Revision, Basis string
	Direct, Managed           armStats
}

// Keep failed attempts in both time and cost denominators. Unknown
// charges invalidate the entire arm's total, including cost per success.
func compare(runs []trial) (comparison, error) {
	var s comparison
	if len(runs) != 4 {
		return s, errors.New("supply four trials for one provider in direct, managed, managed, direct order")
	}
	s.Provider, s.Revision = runs[0].Provider, runs[0].Revision
	if s.Revision == "" {
		return s, errors.New("missing revision")
	}
	switch s.Provider {
	case "codex":
		s.Basis = "GPT-5.6 Luna standard API estimate"
	case "claude-code":
		s.Basis = "Claude Code reported cost"
	default:
		return s, errors.New("unknown provider")
	}
	s.Direct.USD, s.Managed.USD = new(float64), new(float64)
	for i, r := range runs {
		arm, stats := "direct", &s.Direct
		if i == 1 || i == 2 {
			arm, stats = "managed", &s.Managed
		}
		if r.Provider != s.Provider || r.Revision != s.Revision || r.Arm != arm {
			return s, fmt.Errorf("unmatched trial %d", i+1)
		}
		// A missing or null JSON duration also decodes to zero.
		if r.Milliseconds <= 0 {
			return s, fmt.Errorf("trial %d requires a positive duration in milliseconds", i+1)
		}
		// Failed attempts can end before producing an artifact.
		if (r.Status == "passed" || r.Digest != "") && !artifactDigest.MatchString(r.Digest) {
			return s, fmt.Errorf("trial %d requires a valid SHA-256 digest", i+1)
		}
		if r.Status == "passed" && r.Decision == "READY" && r.Results == 1 {
			stats.Passed++
		} else if r.Status != "failed" {
			return s, errors.New("inconsistent outcome")
		}
		stats.MeanMilliseconds += float64(r.Milliseconds) / 2
		cost := r.ReportedUSD
		if r.Provider == "codex" {
			u := r.Tokens
			cost = nil
			if u.Input != nil && u.Output != nil && u.Cached != nil {
				cost = estimate(*u.Input, *u.Cached, *u.Output)
			}
		}
		if cost == nil || *cost < 0 || r.Results != 1 {
			stats.USD = nil
		} else if stats.USD != nil {
			*stats.USD += *cost
		}
	}
	for _, a := range []*armStats{&s.Direct, &s.Managed} {
		if a.USD != nil && a.Passed > 0 {
			v := *a.USD / float64(a.Passed)
			a.USDPerSuccess = &v
		}
	}
	return s, nil
}
func summarize(in io.Reader, out io.Writer) error {
	d := json.NewDecoder(in)
	d.DisallowUnknownFields()
	var trials []trial
	for {
		var t trial
		err := d.Decode(&t)
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if len(trials) == 4 {
			return errors.New("too many trials")
		}
		trials = append(trials, t)
	}
	s, err := compare(trials)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(s)
}
