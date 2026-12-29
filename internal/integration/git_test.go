package integration

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestIntegrate(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		c := exec.Command("git", args...)
		c.Dir = dir
		c.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + c.Dir, "GIT_CONFIG_NOSYSTEM=1"}
		b, e := c.CombinedOutput()
		if e != nil {
			t.Fatalf("%v %s", e, b)
		}
		return strings.TrimSpace(string(b))
	}
	git("init", "-q", "-b", "main")
	git("config", "user.email", "maintainer@example.org")
	git("config", "user.name", "Maintainer")
	write := func(name, body string) {
		if e := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); e != nil {
			t.Fatal(e)
		}
	}
	write("check.sh", "test -f a && test -f b\n")
	git("add", ".")
	git("commit", "-qm", "base")
	base := git("rev-parse", "HEAD")
	tip := func(branch, path, body string) string {
		git("switch", "-qc", branch, base)
		if e := os.MkdirAll(filepath.Dir(filepath.Join(dir, path)), 0700); e != nil {
			t.Fatal(e)
		}
		write(path, body)
		git("add", ".")
		git("commit", "-qm", branch)
		return git("rev-parse", "HEAD")
	}
	left, right, bad := tip("left", "a", "A"), tip("right", "b", "B"), tip("collision", "a", "other")
	nested := tip("nested", "a/b", "nested")
	git("switch", "-q", "main")
	write("scratch", "keep")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	p := Plan{Repo: dir, ID: "demo", Base: base, Check: "check.sh", Changes: []Change{{Task: "left", Commit: left, Paths: []string{"a"}}, {Task: "right", Commit: bad, Paths: []string{"a"}}}}
	if _, e := Preview(ctx, p); e == nil {
		t.Fatal("overlap")
	}
	p.Changes[1] = Change{Task: "right", Commit: nested, Paths: []string{"a/b"}}
	if _, e := Preview(ctx, p); e == nil {
		t.Fatal("prefix collision")
	}
	p.Changes[1] = Change{Task: "right", Commit: right, Paths: []string{"wrong"}}
	if _, e := Preview(ctx, p); e == nil {
		t.Fatal("outside scope")
	}
	p.Changes[1].Paths = []string{"b"}
	outputs := map[string]string{"left": fmt.Sprintf("%x", sha256.Sum256([]byte("A"))), "right": fmt.Sprintf("%x", sha256.Sum256([]byte("B")))}
	if e := MatchOutputs(ctx, p, outputs); e != nil {
		t.Fatal(e)
	}
	outputs["left"] = outputs["right"]
	if e := MatchOutputs(ctx, p, outputs); e == nil {
		t.Fatal("wrong output")
	}
	draft := p
	draft.Batch = &Batch{Mission: "M", Receipt: "R", Artifact: "digest"}
	draft.Changes = []Change{{Task: "left", Commit: "", Paths: []string{"a"}}, {Task: "right", Commit: "", Paths: []string{"b"}}}
	prepared, err := Prepare(ctx, draft, map[string][]byte{"left": []byte("A"), "right": []byte("B")})
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range prepared.Changes {
		if git("rev-parse", c.Commit+"^") != base || git("show", c.Commit+":"+c.Paths[0]) != []string{"A", "B"}[i] || draft.Changes[i].Commit != "" {
			t.Fatal(c)
		}
	}
	if git("status", "--porcelain") != "?? scratch" || git("for-each-ref", "refs/orch") != "" {
		t.Fatal("published during preparation")
	}
	t.Run("bundle", func(t *testing.T) {
		p := draft
		p.Changes = []Change{{Task: "left", Commit: "", Paths: []string{"a", "pkg/z"}}, {Task: "right", Commit: "", Paths: []string{"b"}}}
		wire := `{"version":1,"files":[{"path":"a","data":"QQ=="},{"path":"pkg/z","data":"AP8="}]}`
		data := map[string][]byte{"left": []byte(wire), "right": []byte("B")}
		ready, err := Prepare(ctx, p, data)
		if err != nil {
			t.Fatal(err)
		}
		if git("show", ready.Changes[0].Commit+":pkg/z") != "\x00\xff" || git("show", ready.Changes[0].Commit+":a") != "A" {
			t.Fatal("wrong bundle")
		}
		hashes := map[string]string{"left": fmt.Sprintf("%x", sha256.Sum256(data["left"])), "right": outputs["right"]}
		if err := MatchOutputs(ctx, ready, hashes); err != nil {
			t.Fatal(err)
		}
		ready.Changes[0].Paths = []string{"pkg/z", "a"}
		if err := MatchOutputs(ctx, ready, hashes); err == nil {
			t.Fatal("reordered bundle")
		}
		for _, bad := range []string{
			wire + "\n", strings.Replace(wire, "pkg/z", "b", 1), strings.Replace(wire, "pkg/z", "a", 1),
			strings.Replace(wire, "AP8=", "???", 1), strings.Replace(wire, `"AP8="`, "null", 1),
			strings.Replace(wire, `"version":1`, `"version":0,"version":1`, 1),
		} {
			data["left"] = []byte(bad)
			if _, err := Prepare(ctx, p, data); err == nil {
				t.Fatal("accepted invalid bundle", bad)
			}
		}
	})
	t.Run("edits", func(t *testing.T) {
		p := draft
		p.Base = left
		p.Changes = []Change{{Task: "left", Paths: []string{"a"}, Format: "bundle-v2"}, {Task: "right", Paths: []string{"b"}}}
		old := git("rev-parse", left+":a")
		wire := `{"version":2,"files":[{"path":"a","before":"100644:` + old + `","mode":"delete","data":null}]}`
		data := map[string][]byte{"left": []byte(wire), "right": []byte("B")}
		hashes := map[string]string{"left": fmt.Sprintf("%x", sha256.Sum256(data["left"])), "right": outputs["right"]}
		ready, err := Prepare(ctx, p, data)
		if err != nil {
			t.Fatal(err)
		}
		if git("ls-tree", ready.Changes[0].Commit, "a") != "" || MatchOutputs(ctx, ready, hashes) != nil {
			t.Fatal("missing deletion")
		}
		review, err := Preview(ctx, ready)
		if err != nil || len(review.Edits) != 1 || review.Edits[0].After != "absent" || review.Edits[0].Before != "100644:"+old {
			t.Fatal("review", review, err)
		}
		ready.Changes[0].Format = ""
		if MatchOutputs(ctx, ready, hashes) == nil {
			t.Fatal("unmarked deletion")
		}
		mode := strings.Replace(strings.Replace(wire, "delete", "100755", 1), "null", `"QQ=="`, 1)
		data["left"] = []byte(mode)
		executable, err := Prepare(ctx, p, data)
		if err != nil || !strings.HasPrefix(git("ls-tree", executable.Changes[0].Commit, "a"), "100755 blob "+old) {
			t.Fatal("mode change", err)
		}
		if MatchOutputs(ctx, executable, hashes) == nil {
			t.Fatal("substituted mode for deletion")
		}
		hashes["left"] = fmt.Sprintf("%x", sha256.Sum256(data["left"]))
		if err := MatchOutputs(ctx, executable, hashes); err != nil {
			t.Fatal(err)
		}
		// A supplied commit must obey the same legacy mode restriction as prepare.
		legacy := ready
		legacy.Base = executable.Changes[0].Commit
		legacy.Changes = append([]Change(nil), ready.Changes...)
		legacy.Changes[0].Commit = git("commit-tree", left+"^{tree}", "-p", legacy.Base, "-m", "drop execute bit")
		sibling, err := (repo{ctx, dir}).prepareOne(filepath.Join(t.TempDir(), "index"), legacy.Base, "right", []editFile{{Path: "b", Mode: "100644", Data: []byte("B")}})
		if err != nil {
			t.Fatal(err)
		}
		legacy.Changes[1].Commit = sibling

		legacy.Changes[0].Format = ""
		if _, err := Preview(ctx, legacy); err != nil {
			t.Fatal("invalid test plan", err)
		}
		raw := map[string]string{"left": fmt.Sprintf("%x", sha256.Sum256([]byte("A"))), "right": outputs["right"]}
		if MatchOutputs(ctx, legacy, raw) == nil {
			t.Fatal("unapproved executable demotion")
		}
		executable.Base = bad
		if MatchOutputs(ctx, executable, hashes) == nil {
			t.Fatal("different base content")
		}
		data["left"] = []byte(strings.Replace(mode, "100755", "100644", 1))
		if _, err = Prepare(ctx, p, data); err == nil {
			t.Fatal("unchanged path")
		}
		p.Changes[0].Format = "bundle-v9"
		if _, err = Prepare(ctx, p, data); err == nil {
			t.Fatal("unrecognized format")
		}
	})
	draft.Changes[1].Paths = []string{"a"}
	if _, err := Prepare(ctx, draft, map[string][]byte{"left": []byte("A"), "right": []byte("B")}); err == nil {
		t.Fatal("prepared conflicting outputs")
	}
	review, e := Preview(ctx, p)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = Apply(ctx, p, "wrong"); e == nil {
		t.Fatal("approval")
	}
	if os.Getenv("ORCH_VERIFY_ISOLATION") != "1" {
		return
	}
	bound := p
	bound.Batch = &Batch{Mission: "M", Receipt: "R", Artifact: "digest"}
	batchReview, err := Preview(ctx, bound)
	if err != nil || batchReview.Token == review.Token {
		t.Fatal("unbound batch", err)
	}
	if _, err = Apply(ctx, bound, batchReview.Token); err == nil {
		t.Fatal("missing evidence check")
	}
	rechecked := false
	if _, err = ApplyBatch(ctx, bound, batchReview.Token, func() error { rechecked = true; return ErrConflict }); err == nil || !rechecked {
		t.Fatal("stale batch published")
	}
	checkContendedPublication(t, ctx, bound)
	result, e := Apply(ctx, p, review.Token)
	if e != nil {
		t.Fatal(e)
	}
	if git("show", result.Commit+":a") != "A" || git("show", result.Commit+":b") != "B" {
		t.Fatal("result")
	}
	for _, id := range []string{base, left, right} {
		git("merge-base", "--is-ancestor", id, result.Commit)
	}
	if _, e = Apply(ctx, p, review.Token); e == nil {
		t.Fatal("repeat")
	}
	if _, e := Verify(ctx, p, left); e == nil {
		t.Fatal("worker receipt accepted for merged tree")
	}
	receipt, e := Verify(ctx, p, result.Commit)
	if e != nil || receipt.Tree != result.Tree || receipt.Plan != review.Token || receipt.Commit != result.Commit {
		t.Fatal(receipt, e)
	}
	changed := p
	changed.Changes = append([]Change{}, p.Changes...)
	changed.Changes[0].Task = "other"
	if _, e := Verify(ctx, changed, result.Commit); e == nil {
		t.Fatal("different plan with identical tree")
	}
	if _, e := Rollback(ctx, changed, result.Commit); e == nil {
		t.Fatal("rollback accepted different tasks for same tree")
	}
	restored, e := Rollback(ctx, p, result.Commit)
	if e != nil {
		t.Fatal(e)
	}
	if git("rev-parse", restored+"^{tree}") != git("rev-parse", base+"^{tree}") || git("rev-parse", "HEAD") != base || git("status", "--porcelain") != "?? scratch" {
		t.Fatal("rollback changed checkout")
	}
	git("merge-base", "--is-ancestor", result.Commit, restored)
	if _, e := Verify(ctx, p, result.Commit); e == nil {
		t.Fatal("stale integration receipt after rollback")
	}
	if _, e = Rollback(ctx, p, result.Commit); e == nil {
		t.Fatal("stale rollback")
	}
}

// Hold both commands immediately before update-ref. Neither command may
// rely on its earlier observation that the integration ref was absent.
func checkContendedPublication(t *testing.T, ctx context.Context, p Plan) {
	t.Helper()
	p.ID = "contended"
	v, err := Preview(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	ready := make(chan struct{}, 2)
	release := make(chan struct{})
	type response struct {
		result Result
		err    error
	}
	finished := make(chan response, 2)
	check := func() error {
		ready <- struct{}{}
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	for i := 0; i < 2; i++ {
		go func() { r, err := ApplyBatch(ctx, p, v.Token, check); finished <- response{r, err} }()
	}
	for i := 0; i < 2; i++ {
		select {
		case <-ready:
		case early := <-finished:
			close(release)
			t.Fatal("publication exited before barrier", early.err)
		case <-ctx.Done():
			close(release)
			t.Fatal(ctx.Err())
		}
	}
	close(release)
	a, b := <-finished, <-finished
	if a.err != nil {
		a, b = b, a
	}
	if a.err != nil || b.err != ErrConflict {
		t.Fatal("expected a single winner", a.err, b.err)
	}
	observed, err := Status(ctx, p)
	if err != nil || observed.State != "applied" || observed.Tip != a.result.Commit {
		t.Fatal(observed, err)
	}
	if _, err := Verify(ctx, p, observed.Tip); err != ErrConflict {
		t.Fatal("batch verification needs evidence", err)
	}
	if _, err := VerifyBatch(ctx, p, observed.Tip, nil); err != ErrConflict {
		t.Fatal("missing batch evidence callback", err)
	}
	checked := false
	if _, err := VerifyBatch(ctx, p, observed.Tip, func() error {
		checked = true
		return ErrConflict
	}); !checked || err != ErrConflict {
		t.Fatal("withdrawn batch evidence accepted", err)
	}
}
