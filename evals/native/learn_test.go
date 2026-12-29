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
