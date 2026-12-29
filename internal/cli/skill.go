package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"

	"github.com/Y4NN777/7codagents-orch/internal/skill"
)

func skillError(err error) error {
	switch {
	case errors.Is(err, skill.ErrConflict):
		return &codedError{code: ExitBlocked, kind: "skill_conflict", err: err}
	case errors.Is(err, skill.ErrMissing):
		return failf("skill_not_found", err)
	case errors.Is(err, skill.ErrAmbiguous):
		return &codedError{code: ExitBlocked, kind: "ambiguous_skill", err: err}
	default:
		return &codedError{code: ExitBlocked, kind: "invalid_skill", err: err}
	}
}
func skillCommand(args []string) (any, error) {
	if len(args) == 0 {
		return nil, usagef("skill requires a discovery or profile subcommand")
	}
	action := args[0]
	fs := newFlagSet("skill " + action)
	var roots, files stringList
	var query, name, previous string
	fs.Var(&roots, "root", "scope=directory (repeatable)")
	switch action {
	case "evaluate":
		old := fs.String("previous", "", "previous package")
		candidate := fs.String("candidate", "", "candidate package")
		path := fs.String("suite", "", "suite file")
		if err := parseFlags(fs, args[1:]); err != nil {
			return nil, err
		}
		if *old == "" || *candidate == "" || *path == "" {
			return nil, usagef("evaluate requires --previous --candidate --suite")
		}
		suite, err := readSuite(*path)
		if err != nil {
			return nil, err
		}
		report, err := skill.Evaluate(*old, *candidate, suite)
		if err != nil {
			return nil, skillError(err)
		}
		return report, nil
	case "consolidate", "archive", "promote", "export", "install", "update", "restore", "remove", "history", "pin", "unpin", "lock", "unlock", "disable", "enable":
		return profileCommand(action, args[1:])
	case "list":
		fs.StringVar(&query, "query", "", "search metadata")
	case "inspect", "load", "doctor":
		fs.StringVar(&name, "name", "", "skill name")
		if action == "load" {
			fs.Var(&files, "file", "additional text resource")
			fs.StringVar(&previous, "if-digest", "", "previous selection digest")
		}
	default:
		return nil, usagef("unknown skill command %q", action)
	}
	if err := parseFlags(fs, args[1:]); err != nil {
		return nil, err
	}
	if len(roots) == 0 {
		return nil, usagef("skill requires --root scope=directory")
	}
	if action == "list" {
		entries, err := skill.Search(roots, query)
		if err != nil {
			return nil, skillError(err)
		}
		return map[string]any{"skills": entries}, nil
	}
	if name == "" {
		return nil, usagef("skill %s requires --name", action)
	}
	entry, err := skill.Resolve(roots, name)
	if err != nil {
		return nil, skillError(err)
	}
	switch action {
	case "doctor":
		missing := entry.Missing()
		result := map[string]any{"skill": entry, "missing": missing}
		if len(missing) > 0 {
			return result, &codedError{code: ExitUnsupported, kind: "missing_prerequisites", err: errors.New("skill prerequisites unavailable")}
		}
		return result, nil
	case "load":
		content, err := entry.Load(files, previous)
		if err != nil {
			return nil, skillError(err)
		}
		return content, nil
	default:
		p, err := skill.Inspect(entry.Path)
		if err != nil {
			return nil, skillError(err)
		}
		return map[string]any{"skill": entry, "digest": p.Digest, "files": p.Files}, nil
	}
}

func profileCommand(action string, args []string) (any, error) {
	fs := newFlagSet("skill " + action)
	r := skill.Request{Action: action}
	var to, path string
	fs.StringVar(&r.Name, "name", "", "skill name")
	fs.StringVar(&r.Profile, "profile", "", "existing profile directory")
	if action != "history" {
		fs.StringVar(&r.Approval, "approve", "", "exact preview approval")
	}
	switch action {
	case "consolidate":
		fs.StringVar(&r.Peer, "from", "", "contributing skill in the same profile")
		fs.StringVar(&path, "suite", "", "matched review cases")
	case "archive":
		fs.StringVar(&r.Peer, "into", "", "merged skill in the same profile")
	case "export":
		fs.StringVar(&to, "to", "", "existing external parent directory")
	case "promote":
		fs.StringVar(&path, "suite", "", "suite file")
		fs.StringVar(&r.Evidence, "evidence", "", "source identifier")
		fallthrough
	case "install", "update":
		fs.StringVar(&r.Source, "source", "", "source package directory")
	case "restore":
		fs.StringVar(&r.Version, "digest", "", "previous package digest")
	}
	if err := parseFlags(fs, args); err != nil {
		return nil, err
	}
	if r.Profile == "" || r.Name == "" {
		return nil, usagef("skill %s requires --profile and --name", action)
	}
	if action == "export" {
		if to == "" {
			return nil, usagef("export requires --to")
		}
		v, err := skill.Export(r.Profile, r.Name, to, r.Approval)
		if err != nil {
			return nil, skillError(err)
		}
		return v, nil
	}
	if action == "history" {
		records, err := skill.History(r.Profile, r.Name)
		if err != nil {
			return nil, skillError(err)
		}
		return map[string]any{"history": records}, nil
	}
	if action == "restore" && r.Version == "" {
		return nil, usagef("restore requires --digest")
	}
	if (action == "install" || action == "update") && r.Source == "" {
		return nil, usagef("%s requires --source", action)
	}
	if action == "archive" && r.Peer == "" {
		return nil, usagef("archive requires --into")
	}
	if action == "consolidate" && (r.Peer == "" || path == "") {
		return nil, usagef("consolidate requires --from --suite")
	}
	if action == "promote" || action == "consolidate" {
		if action == "promote" && (path == "" || r.Evidence == "" || r.Source == "") {
			return nil, usagef("promote requires --source --suite --evidence")
		}
		suite, err := readSuite(path)
		if err != nil {
			return nil, err
		}
		r.Suite = suite
	}
	preview, err := skill.Change(r)
	if err != nil {
		return nil, skillError(err)
	}
	return preview, nil
}

func readSuite(path string) (skill.Suite, error) {
	var suite skill.Suite
	f, err := os.Open(path)
	if err != nil {
		return suite, failf("suite", err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if err != nil || len(data) > 1<<20 {
		return suite, usagef("unreadable or oversized suite")
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if d.Decode(&suite) != nil || d.Decode(new(any)) != io.EOF {
		return suite, usagef("invalid suite JSON")
	}
	return suite, nil
}
