package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"testing"
	"time"
)

func TestRestartAudit(t *testing.T) {
	data, e := os.ReadFile("../results/restarts.jsonl")
	if e != nil {
		t.Fatal(e)
	}
	if e = auditRestart(bytes.NewReader(data), io.Discard); e != nil {
		t.Fatal(e)
	}
	for label, edit := range map[string]func(*restartRecord, restartRecord){
		"duration":  func(r *restartRecord, p restartRecord) { r.Started = p.Finished.Add(time.Minute) },
		"process":   func(r *restartRecord, p restartRecord) { r.Process = p.Process },
		"session":   func(r *restartRecord, _ restartRecord) { r.SessionHash = r.Digest },
		"workspace": func(r *restartRecord, _ restartRecord) { r.WorkspaceDigest = r.Digest },
		"drift":     func(r *restartRecord, _ restartRecord) { r.PromptDigest = r.Digest },
	} {
		lines := bytes.Split(data, []byte("\n"))
		var r, p restartRecord
		if e = json.Unmarshal(lines[4], &p); e != nil {
			t.Fatal(e)
		}
		if e = json.Unmarshal(lines[5], &r); e != nil {
			t.Fatal(e)
		}
		edit(&r, p)
		lines[5], e = json.Marshal(r)
		if e != nil {
			t.Fatal(e)
		}
		if auditRestart(bytes.NewReader(bytes.Join(lines, []byte("\n"))), io.Discard) == nil {
			t.Fatal(label)
		}
	}
}
