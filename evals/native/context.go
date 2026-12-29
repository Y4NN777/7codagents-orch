package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/cli"
	"github.com/Y4NN777/7codagents-orch/internal/coordination"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/skill"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

type rendering struct {
	SourceID, NoteDigest, PromptDigest string
	SourceRevision, NoteRevision       int64
}
type chain struct {
	Render                         *rendering `json:"render,omitempty"`
	Row, Parent                    string
	Scheduled                      bool
	Format, Skill, TableDigest     string
	Tasks, TableBytes, PromptBytes int
}

func invoke(app *cli.App, args ...string) (map[string]any, error) {
	var out bytes.Buffer
	app.Stdout = &out
	code := app.Run(append([]string{"--json"}, args...))
	var e cli.Envelope
	if err := json.Unmarshal(out.Bytes(), &e); err != nil {
		return nil, err
	}
	result, _ := e.Result.(map[string]any)
	if code != 0 {
		return result, fmt.Errorf("%s %s failed (%d)", args[0], args[1], code)
	}
	return result, nil
}

// A disposable profile makes the comparison gate part of prompt construction.
func (c *chain) instruction(root, id string) (string, error) {
	const resource = "references/select.txt"
	const template = "Apply only row {{input}}. Treat every other row as inactive."
	for _, v := range []string{"old", "new"} {
		dir := filepath.Join(root, v, "greet")
		if err := os.MkdirAll(filepath.Join(dir, "references"), 0700); err != nil {
			return "", err
		}
		text := template
		if v == "old" {
			text = "Apply all rows for {{input}}."
		}
		if err := os.WriteFile(filepath.Join(dir, resource), []byte(text), 0600); err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: greet\ndescription: Select one greeting rule\n---\nUse the selected reference.\n"), 0600); err != nil {
			return "", err
		}
	}
	r := skill.Request{Profile: root, Name: "greet", Action: "install", Source: filepath.Join(root, "old", "greet")}
	for i := 0; i < 2; i++ {
		if i == 1 {
			r.Action, r.Source, r.Approval, r.Evidence = "promote", filepath.Join(root, "new", "greet"), "", "single-row"
			r.Suite = skill.Suite{Version: "1", Cases: []skill.Case{{Resource: resource, Input: id, Expected: "Apply only row " + id + ". Treat every other row as inactive."}}}
		}
		preview, err := skill.Change(r)
		if err != nil {
			return "", err
		}
		r.Approval = preview.Approval
		applied, err := skill.Change(r)
		if err != nil {
			return "", err
		}
		c.Skill = applied.After
	}
	entry, err := skill.Resolve([]string{"user=" + filepath.Join(root, "skills")}, "greet")
	if err != nil {
		return "", err
	}
	loaded, err := entry.Load([]string{resource}, "")
	if err != nil {
		return "", err
	}
	if loaded.Text[resource] != template {
		return "", errors.New("unexpected reference")
	}
	return strings.Replace(loaded.Text[resource], "{{input}}", id, 1), nil
}

// Only static fixture strings enter generated scripts. The note is checked
// against the independently pinned fan-in before any model sees its contents.
func (c *chain) context(app *cli.App, root, id string) (string, error) {
	if id != "R05" && id != "R10" {
		return "", errors.New("unknown fixture row")
	}
	directive, err := c.instruction(root, id)
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(rules())
	if err != nil {
		return "", err
	}
	c.TableDigest = fmt.Sprintf("sha256:%x", sha256.Sum256(raw))
	if err := os.Mkdir(filepath.Join(root, "tasks"), 0700); err != nil {
		return "", err
	}
	var tasks []mission.Task
	for _, a := range []struct{ name, script, want string }{
		{"select", "printf '%s' '" + directive + "'", directive},
		{"rows", "printf '%s' '" + string(raw) + "'", string(raw)},
		{"bundle", "cat select; printf '\\n'; cat rows", directive + "\n" + string(raw)},
	} {
		if err := os.WriteFile(filepath.Join(root, "tasks", a.name+".sh"), []byte(a.script), 0600); err != nil {
			return "", err
		}
		tasks = append(tasks, mission.Task{ID: a.name, State: "Pending", ContractDigest: fmt.Sprintf("v1:%s:%x:%x", a.name, sha256.Sum256([]byte(a.script)), sha256.Sum256([]byte(a.want)))})
	}
	plan, err := coordination.Compile(root, tasks, []mission.Dependency{{TaskID: "bundle", PrerequisiteID: "select"}, {TaskID: "bundle", PrerequisiteID: "rows"}}, 2)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := plan.Execute(ctx, root, func(e coordination.Event) error {
		if e.Phase == "verified" {
			c.Tasks++
		}
		return nil
	}); err != nil {
		return "", err
	}
	if _, err := invoke(app, "knowledge", "put", "--scope", "project", "--id", "bundle", "--mission", "M", "--expect", "0", "--file", filepath.Join(root, "results", "bundle")); err != nil {
		return "", err
	}
	data, err := invoke(app, "mission", "context", "--id", "M", "--query", "bundle", "--scope", "project")
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(data["untrusted_notes"])
	if err != nil {
		return "", err
	}
	var notes []store.Note
	if json.Unmarshal(b, &notes) != nil || len(notes) != 1 || notes[0].Stale || notes[0].Body != directive+"\n"+string(raw) || c.Tasks != 3 {
		return "", errors.New("invalid context projection")
	}
	heading, body, _ := strings.Cut(notes[0].Body, "\n")
	var records []rule
	if err := json.Unmarshal([]byte(body), &records); err != nil {
		return "", err
	}
	table, err := renderRules(c.Format, records)
	if err != nil {
		return "", err
	}
	c.TableBytes = len(table)
	text := statement(id) + "\n" + heading + "\n" + table
	n := notes[0]
	if n.Scope != "project" || n.ID != "bundle" || n.Mission != "M" || n.SourceRevision < 1 || n.Revision != 1 || !artifactDigest.MatchString(n.Digest) {
		return "", errors.New("unexpected source identity")
	}
	c.Render = &rendering{SourceID: n.ID, NoteDigest: n.Digest, SourceRevision: n.SourceRevision, NoteRevision: n.Revision, PromptDigest: sum([]byte(text))}
	c.PromptBytes = len(text)
	return text, nil
}
