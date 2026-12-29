package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/Y4NN777/7codagents-orch/internal/cli"
	"github.com/Y4NN777/7codagents-orch/internal/contextpack"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"github.com/Y4NN777/7codagents-orch/internal/store/sqlite"
	"github.com/Y4NN777/7codagents-orch/internal/workspace"
)

type longRecord struct {
	Stage                                  int
	Requested, Selected, Digest, Canonical string
	Bytes, Sources                         int
	Linked                                 bool
	parent                                 []string
	task                                   longTask
	approved                               string
}

func seedInventory(path string) error {
	db, err := sqlite.Open(path)
	if err != nil {
		return err
	}
	defer db.Close()
	for i := 1; i <= records; i++ {
		if _, err := db.PutNote(context.Background(), store.Note{ID: region(i), Scope: "project", Mission: "M", Body: catalog(i)}, 0); err != nil {
			return err
		}
	}
	return nil
}
func (r *longRecord) preview(app *cli.App) ([]string, error) {
	args := []string{"mission", "context", "--id", "M", "--format", r.Requested, "--scope", "project", "--query", "Catalog", "--max-bytes", "65536"}
	launch := []string{"--context-format", r.Requested, "--context-query", "Catalog", "--context-scope", "project", "--context-max-bytes", "65536"}
	data, err := invoke(app, args...)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	var result contextpack.Result
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, err
	}
	if len(result.Sources) != records || result.Bytes != len(result.Text) || sum([]byte(result.Text)) != result.Digest {
		return nil, errors.New("incomplete release context")
	}
	r.Selected, r.Digest, r.Canonical = result.Format, result.Digest, result.Canonical
	r.Sources, r.Bytes = len(result.Sources), result.Bytes
	return append(launch, "--context-digest", r.Digest), nil
}

func (r *longRecord) verify(dst, digest string) error {
	b, err := os.ReadFile(filepath.Join(dst, r.task.file))
	if err != nil || string(b) != r.task.want || sum(b) != digest || !r.Linked {
		return errors.New("release artifact or manifest mismatch")
	}
	if err := os.WriteFile(filepath.Join(r.task.src, r.task.file), b, 0644); err != nil {
		return err
	}
	a, err := workspace.ArtifactDigest(r.task.src)
	if err != nil {
		return err
	}
	actual, err := workspace.ArtifactDigest(dst)
	if err != nil {
		return err
	}
	if a != actual {
		return errors.New("out-of-scope release edits")
	}
	r.approved = string(b)
	return nil
}

func runLong(provider, format string, out io.Writer) error {
	if os.Getenv("ORCH_EVAL_CONFIRM") != "YES" || (provider != "codex" && provider != "claude-code") || (format != "json" && format != "toon" && format != "auto" && format != "markdown") {
		return errors.New("long trials require explicit confirmation, provider and format")
	}
	var parent []string
	for i := 1; i <= len(columns); i++ {
		r := &longRecord{Requested: format, Stage: i, parent: parent}
		t := trial{Provider: provider, Arm: format, Status: "failed", Long: r}
		err := t.run()
		if err == nil && t.Decision == "READY" && r.approved != "" && t.Results == 1 {
			t.Status = "passed"
		}
		if writeErr := json.NewEncoder(out).Encode(t); writeErr != nil {
			return writeErr
		}
		if err != nil {
			return fmt.Errorf("stage %d: %w", i, err)
		}
		if t.Status != "passed" || provider == "codex" && (t.EstimatedUSD == nil || *t.EstimatedUSD > 0.75) || provider == "claude-code" && (t.ReportedUSD == nil || *t.ReportedUSD > 0.75) {
			return errors.New("incomplete stage or missing/out-of-range cost")
		}
		parent = append(parent, r.approved)
	}
	return nil
}
