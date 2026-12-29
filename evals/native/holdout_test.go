package main

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
)

func TestLongHoldout(t *testing.T) {
	data, err := os.ReadFile("../results/long.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	run := func(data []byte) []holdoutFold {
		t.Helper()
		var out bytes.Buffer
		if err := holdoutLong(bytes.NewReader(data), &out); err != nil {
			t.Fatal(err)
		}
		var rows []holdoutFold
		if err := json.Unmarshal(out.Bytes(), &rows); err != nil || len(rows) != 6 {
			t.Fatal(out.String(), err)
		}
		for _, row := range rows {
			if row.Training != 6 || row.Sources != 80 || len(row.Arms) != 4 || row.Selected == "auto" || row.Arms[row.Selected].USD <= 0 {
				t.Fatal(row)
			}
		}
		return rows
	}
	original := run(data)
	lines := bytes.Split(data, []byte("\n"))
	// Change every Claude arm of the first stage. Its choice must remain
	// unchanged, even though other folds can learn from that stage.
	for _, i := range []int{0, 3, 6, 9} {
		var r trial
		if err := json.Unmarshal(lines[i], &r); err != nil {
			t.Fatal(err)
		}
		*r.ReportedUSD = 0.7
		if r.Arm == "json" {
			*r.ReportedUSD = 0.00001
		}
		lines[i], err = json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
	}
	changed := run(bytes.Join(lines, []byte("\n")))
	if original[0].Selected != changed[0].Selected || original[0].Prediction != changed[0].Prediction || original[0].Arms["json"].USD == changed[0].Arms["json"].USD {
		t.Fatal("held-out cost influenced selection")
	}
	var out bytes.Buffer
	if err := holdoutLong(bytes.NewReader(bytes.Join(lines[1:], []byte("\n"))), &out); err == nil || out.Len() != 0 {
		t.Fatal("incomplete series accepted")
	}
}
