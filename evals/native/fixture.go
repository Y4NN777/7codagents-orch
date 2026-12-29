// Command native runs one explicitly authorized matched trial.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/verification"
	"github.com/Y4NN777/7codagents-orch/internal/workspace"
)

const prompt = "Edit only greet.sh in the current workspace. Implement --shout by converting the whole greeting to uppercase using Bash parameter expansion. Preserve the default and named greetings and existing error behavior. Change the file directly, do not commit or change tests. Do not run tests, the evaluator runs them independently. Work only in this directory. Reply briefly."

func fixture(path, root string) (string, mission.Goal, error) {
	src := filepath.Join(root, "source")
	g := mission.Goal{Statement: prompt}
	if err := workspace.CopyTree(path, src); err != nil {
		return "", g, err
	}
	script := filepath.Join(src, "greet.sh")
	b, err := os.ReadFile(script)
	if err != nil {
		return "", g, err
	}
	block := []byte("if (( shout )); then\n  message=${message^^}\nfi\n")
	if bytes.Count(b, block) != 1 {
		return "", g, errors.New("unexpected fixture")
	}
	if err := os.WriteFile(script, bytes.Replace(b, block, nil, 1), 0755); err != nil {
		return "", g, err
	}
	for _, id := range []string{"acceptance", "regression"} {
		rel := "tests/" + id + ".sh"
		data, err := os.ReadFile(filepath.Join(src, rel))
		if err != nil {
			return "", g, err
		}
		g.Criteria = append(g.Criteria, mission.Criterion{ID: id, Mandatory: true, Statement: id})
		g.Constraints = append(g.Constraints, fmt.Sprintf("check:%s:%x:%s", id, sha256.Sum256(data), rel))
	}
	return src, g, nil
}
func preflight(src string, g mission.Goal, root string) error {
	w, err := workspace.Materialize(src, filepath.Join(root, "before"))
	if err != nil {
		return err
	}
	digest, err := workspace.ArtifactDigest(src)
	if err != nil {
		return err
	}
	profile := verification.Native(workspace.Artifact{Revision: w.Revision, Digest: digest})
	report, err := profile.Run(context.Background(), w.Root, g)
	if err != nil {
		return err
	}
	if len(report.Criteria) != 2 || report.Criteria[0].Status != "failed" || report.Criteria[1].Status != "passed" {
		return fmt.Errorf("expected failing acceptance and passing regression: %v", report.Criteria)
	}
	return nil
}

// GPT-5.6 Luna standard API equivalent, USD per million tokens.
// Input includes cached tokens. Output includes reasoning.
func estimate(input, cached, output int64) *float64 {
	if input > 272000 || cached < 0 || input < cached || output < 0 {
		return nil
	}
	usd := (float64(input-cached)*0.20 + float64(cached)*0.02 + float64(output)*1.20) / 1e6
	return &usd
}
