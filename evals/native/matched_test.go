package main

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
)

func TestMatchedContexts(t *testing.T) {
	data, err := os.ReadFile("../results/chain.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	controls, err := os.ReadFile("../results/chain-controls.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	records := append(data, controls...)
	var out bytes.Buffer
	if err := matched(bytes.NewReader(records), &out); err != nil {
		t.Fatal(err)
	}
	var rows []trial
	for _, line := range bytes.Split(bytes.TrimSpace(records), []byte("\n")) {
		var r trial
		if err := json.Unmarshal(line, &r); err != nil {
			t.Fatal(err)
		}
		rows = append(rows, r)
	}
	for _, change := range []func(*trial){
		func(r *trial) { r.Revision = rows[1].Revision },
		func(r *trial) { r.Chain.Parent = rows[1].Chain.Parent },
		func(r *trial) { r.Arm = "toon" },
		func(r *trial) { r.Chain.PromptBytes-- },
	} {
		var r trial
		b, _ := json.Marshal(rows[8])
		if err := json.Unmarshal(b, &r); err != nil {
			t.Fatal(err)
		}
		change(&r)
		altered, _ := json.Marshal(r)
		if matched(bytes.NewReader(bytes.Replace(records, b, altered, 1)), &out) == nil {
			t.Fatal("unmatched control")
		}
	}
}
