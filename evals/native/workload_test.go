package main

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
)

func TestWorkloadHoldout(t *testing.T) {
	var lines [][]byte
	for _, name := range []string{"chain", "chain-controls", "long"} {
		data, err := os.ReadFile("../results/" + name + ".jsonl")
		if err != nil {
			t.Fatal(err)
		}
		lines = append(lines, bytes.Split(bytes.TrimSpace(data), []byte("\n"))...)
	}
	run := func(rows [][]byte, valid bool) []holdoutFold {
		t.Helper()
		var out bytes.Buffer
		err := holdoutWorkload(bytes.NewReader(bytes.Join(rows, []byte("\n"))), &out)
		if !valid {
			if err == nil || out.Len() != 0 {
				t.Fatal("accepted incomplete or mixed records")
			}
			return nil
		}
		if err != nil {
			t.Fatal(err)
		}
		var folds []holdoutFold
		if err := json.Unmarshal(out.Bytes(), &folds); err != nil || len(folds) != 6 {
			t.Fatal("invalid result", err)
		}
		return folds
	}
	original := run(lines, true)
	for i, row := range original {
		if row.Training != 4+2*(i/3) || row.Sources != 80 || row.Selected != []string{"json", "toon"}[i/3] || row.TrainOn != "handoff" || row.TestOn != "catalog" || len(row.Arms) != 4 {
			t.Fatal(row)
		}
	}
	// Neither the stage being evaluated nor another stage of the same
	// workload may inform any prediction.
	for i := 10; i < 22; i++ {
		var tr trial
		if err := json.Unmarshal(lines[i], &tr); err != nil {
			t.Fatal(err)
		}
		*tr.ReportedUSD = 0.5
		if tr.Arm == "toon" {
			*tr.ReportedUSD = 0.001
		}
		lines[i], _ = json.Marshal(tr)
	}
	changed := run(lines, true)
	for i, row := range original {
		if row.Prediction != changed[i].Prediction || row.Selected != changed[i].Selected {
			t.Fatal("leakage", i)
		}
	}
	// Change the training cost of JSON on Claude only. The selection must
	// follow that change without altering Codex's choice or price.
	var training trial
	if err := json.Unmarshal(lines[0], &training); err != nil {
		t.Fatal(err)
	}
	*training.ReportedUSD = 0.7
	lines[0], _ = json.Marshal(training)
	shifted := run(lines, true)
	for i, row := range shifted {
		if row.Selected != "toon" || i >= 3 && row.Prediction != original[i].Prediction {
			t.Fatal(row)
		}
	}
	run(lines[1:], false)
	run(append(lines, lines[0]), false)
	var tr trial
	if err := json.Unmarshal(lines[0], &tr); err != nil {
		t.Fatal(err)
	}
	tr.Long = &longRecord{}
	lines[0], _ = json.Marshal(tr)
	run(lines, false)
}
