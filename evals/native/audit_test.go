package main

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestChainAudit(t *testing.T) {
	raw, err := os.ReadFile("../results/chain.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := audit(bytes.NewReader(raw), &output); err != nil {
		t.Fatal(err)
	}
	var rows []trial
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var r trial
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatal(err)
		}
		rows = append(rows, r)
	}
	for _, mutate := range []func(*trial){
		func(r *trial) { r.Chain.Parent = sum([]byte("wrong")) },
		func(r *trial) { r.Chain.Scheduled = false },
		func(r *trial) {
			r.Chain.Render = &rendering{SourceID: "bundle", SourceRevision: 2, NoteRevision: 1, NoteDigest: r.Chain.TableDigest, PromptDigest: sum([]byte("changed"))}
		},
		func(r *trial) { r.Tokens.Output = nil },
		func(r *trial) { r.Chain.TableBytes++ },
		func(r *trial) { r.Status = "failed" },
		func(r *trial) { r.EstimatedUSD = nil },
	} {
		var r trial
		b, _ := json.Marshal(rows[1])
		if err := json.Unmarshal(b, &r); err != nil {
			t.Fatal(err)
		}
		mutate(&r)
		altered, _ := json.Marshal(r)
		input := bytes.Replace(raw, b, altered, 1)
		if bytes.Equal(input, raw) || audit(bytes.NewReader(input), &output) == nil {
			t.Fatal("accepted altered evidence")
		}
	}
}
