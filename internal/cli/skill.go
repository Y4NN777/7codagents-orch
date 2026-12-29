package cli

import (
	"errors"

	"github.com/Y4NN777/7codagents-orch/internal/skill"
)

func skillError(err error) error {
	switch {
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
		return nil, usagef("skill requires list, inspect, load or doctor")
	}
	action := args[0]
	fs := newFlagSet("skill " + action)
	var roots, files stringList
	var query, name, previous string
	fs.Var(&roots, "root", "scope=directory (repeatable)")
	switch action {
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
