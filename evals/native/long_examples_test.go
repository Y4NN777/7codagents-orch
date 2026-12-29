package main

import (
	"bytes"
	"encoding/json"
	"github.com/Y4NN777/7codagents-orch/internal/contextpack"
	"io"
	"testing"
)

func TestLongExamples(t *testing.T) {
	var out bytes.Buffer
	if err := examplesLong("codex", "/tmp/example", &out); err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(&out)
	for i := 0; i < 3; i++ {
		canonical := ""
		for _, format := range []string{"markdown", "json", "toon", "auto"} {
			var r contextpack.Result
			if err := dec.Decode(&r); err != nil {
				t.Fatal(err)
			}
			if canonical == "" {
				canonical = r.Canonical
			}
			if r.Digest != sum([]byte(r.Text)) || r.Canonical != canonical || len(r.Sources) != records {
				t.Fatal(i, format)
			}
		}
	}
	if dec.Decode(new(any)) != io.EOF {
		t.Fatal("extra rows")
	}
}
