package skill

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestMatchedEvaluation(t *testing.T) {
	old, next := sample(t), sample(t)
	write(t, old, "references/demo.txt", "old {{input}}")
	write(t, next, "references/demo.txt", "new {{input}}")
	suite := Suite{Version: "1", Cases: []Case{
		{Resource: "references/demo.txt", Input: "PRIVATE", Expected: "new PRIVATE"},
		{Resource: "references/demo.txt", Input: "B", Expected: "old B"},
		{Resource: "references/missing.txt", Input: "C", Expected: "C"},
	}}
	report, err := Evaluate(old, next, suite)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Trials) != 9 || report.Regressions != 1 || report.Gains != 1 || report.Eligible {
		t.Fatal(report)
	}
	if report.Trials[0].Usage != "skipped" || report.Trials[1].Usage != "used" || report.Trials[1].Verified || !report.Trials[2].Verified || report.Trials[8].Usage != "missing" {
		t.Fatal(report.Trials)
	}
	b, _ := json.Marshal(report)
	if bytes.Contains(b, []byte("PRIVATE")) || bytes.Contains(b, []byte(old)) {
		t.Fatal("raw data exported")
	}
	again, _ := Evaluate(old, next, suite)
	c, _ := json.Marshal(again)
	if !bytes.Equal(b, c) {
		t.Fatal("unstable")
	}
	suite.Cases = suite.Cases[:1]
	if ok, err := Evaluate(old, next, suite); err != nil || !ok.Eligible {
		t.Fatal(ok, err)
	}
	write(t, next, "references/demo.txt", "no slot")
	bad, err := Evaluate(old, next, suite)
	if err != nil || bad.Trials[2].Usage != "loaded" || bad.Eligible {
		t.Fatal(bad, err)
	}
	suite.Cases[0].Resource = "../secret"
	if _, err := Evaluate(old, next, suite); err == nil {
		t.Fatal("path")
	}
}
