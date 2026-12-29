package main

import (
	"bytes"
	"encoding/json"
	"github.com/Y4NN777/7codagents-orch/internal/contextpack"
	"io"
	"os"
	"testing"
)

func TestLearn(t *testing.T) {
	data, e := os.ReadFile("../results/long.jsonl")
	if e != nil {
		t.Fatal(e)
	}
	var b bytes.Buffer
	if e = learn(bytes.NewReader(data), &b, "catalog"); e != nil {
		t.Fatal(e)
	}
	if bytes.Count(b.Bytes(), []byte("\n")) != 24 {
		t.Fatal("missing observations")
	}
	var row contextpack.Observation
	if e = json.NewDecoder(&b).Decode(&row); e != nil || row.Basis != "reported" || row.Mode != "full" || !row.Verified {
		t.Fatal(e, row)
	}
	if learn(bytes.NewReader(data[:len(data)/2]), io.Discard, "catalog") == nil {
		t.Fatal("partial series")
	}
}

func TestLearnResend(t *testing.T) {
	f, err := os.Open("../results/sessions.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out bytes.Buffer
	if err = learn(f, &out, "catalog-session"); err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	dec := json.NewDecoder(&out)
	for dec.More() {
		var row contextpack.Observation
		if err = dec.Decode(&row); err != nil {
			t.Fatal(err)
		}
		counts[row.Mode]++
	}
	t.Log(counts)
	if counts["resend"] != 9 || counts["full"] != 11 {
		t.Error("full follow-ups pooled with launches")
	}
}
