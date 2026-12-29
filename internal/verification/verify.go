// Package verification runs precommitted Bash checks on copies of trusted
// local fixtures. It never takes a pass/fail claim from the worker.
package verification

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/execution"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/workspace"
)

type Result struct {
	ID       string `json:"criterion_id"`
	Status   string `json:"status"`
	Detail   string `json:"detail"`
	Evidence string `json:"evidence_ref,omitempty"`
}

type Report struct {
	Artifact          workspace.Artifact
	Criteria          []Result
	Started, Finished time.Time
	Decision          string
}

type pin struct{ digest, path string }

var hexDigest = regexp.MustCompile("^[0-9a-f]{64}$")

func pins(g mission.Goal) (map[string]pin, bool) {
	known := map[string]bool{}
	for _, c := range g.Criteria {
		known[c.ID] = true
	}
	checks := map[string]pin{}
	for _, constraint := range g.Constraints {
		if !strings.HasPrefix(constraint, "check:") {
			continue
		}
		parts := strings.SplitN(constraint, ":", 4)
		if len(parts) != 4 || !known[parts[1]] || !hexDigest.MatchString(parts[2]) || !filepath.IsLocal(parts[3]) || filepath.Clean(parts[3]) != parts[3] {
			return nil, false
		}
		if _, exists := checks[parts[1]]; exists {
			return nil, false
		}
		checks[parts[1]] = pin{parts[2], parts[3]}
	}
	return checks, true
}

func Run(ctx context.Context, root string, g mission.Goal) (Report, error) {
	return Profile{}.Run(ctx, root, g)
}
func (profile Profile) Run(ctx context.Context, root string, g mission.Goal) (Report, error) {
	report := Report{Started: time.Now().UTC(), Decision: "READY"}
	artifact, err := profile.Fingerprint(root)
	if err != nil {
		return report, err
	}
	report.Artifact = artifact
	checks, valid := pins(g)
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	// This first profile requires a check for every listed criterion.
	if !valid || len(g.Criteria) == 0 || len(g.Criteria) > 32 {
		report.Decision = "BLOCKED"
	}
	for _, c := range g.Criteria {
		result := Result{ID: c.ID, Status: "unknown", Detail: "missing or invalid check constraint"}
		if p, ok := checks[c.ID]; ok && len(g.Criteria) <= 32 {
			result = profile.check(ctx, root, artifact, c.ID, p)
		}
		report.Criteria = append(report.Criteria, result)
		if result.Status == "failed" {
			report.Decision = "FAILED"
		} else if result.Status != "passed" && report.Decision == "READY" {
			report.Decision = "BLOCKED"
		}
	}
	if after, err := profile.Fingerprint(root); err != nil || after != artifact {
		report.Decision = "BLOCKED"
	}
	report.Finished = time.Now().UTC()
	return report, nil
}

func (profile Profile) check(ctx context.Context, root string, a workspace.Artifact, id string, p pin) Result {
	r := Result{ID: id, Status: "unknown", Detail: "snapshot unavailable"}
	if ctx.Err() != nil {
		r.Detail = "verification deadline"
		return r
	}
	temp, err := os.MkdirTemp("", "orch-verify-")
	if err != nil {
		return r
	}
	defer os.RemoveAll(temp)
	dir := filepath.Join(temp, "artifact")
	if err := workspace.CopyArtifact(root, dir); err != nil {
		return r
	}
	if digest, err := workspace.ArtifactDigest(dir); err != nil || digest != a.Digest {
		return r
	}
	r.Detail = "missing or changed check"
	f, err := os.Open(filepath.Join(dir, p.path))
	if err != nil {
		return r
	}
	h := sha256.New()
	_, err = io.Copy(h, f)
	f.Close()
	if err != nil || fmt.Sprintf("%x", h.Sum(nil)) != p.digest {
		return r
	}
	r.Evidence = "sha256:" + p.digest
	out, err := execution.Run(ctx, execution.Spec{
		Dir: dir, Argv: profile.command(dir, p.path), Timeout: 10 * time.Second,
		Env:        []string{"PATH=/usr/bin:/bin", "HOME=" + temp, "TMPDIR=" + temp, "LANG=C", "TZ=UTC"},
		StdoutPath: filepath.Join(temp, "stdout"), StderrPath: filepath.Join(temp, "stderr"),
	})
	if err != nil {
		r.Detail = "verifier could not run"
		return r
	}
	r.Detail = fmt.Sprintf("%s (exit %d, signal %d)", out.Outcome, out.ExitCode, out.Signal)
	switch {
	case out.Outcome == execution.Exited && out.ExitCode == 0:
		r.Status = "passed"
	case out.Outcome == execution.Failed && out.ExitCode == 77:
		r.Status = "skipped"
	default:
		r.Status = "failed"
	}
	if digest, err := workspace.ArtifactDigest(dir); err != nil || digest != a.Digest {
		r.Status = "failed"
		r.Detail = "check changed artifact"
	}
	return r
}
