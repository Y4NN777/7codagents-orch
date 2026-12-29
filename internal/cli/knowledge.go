package cli

import (
	"context"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

func knowledge(open storeOpener, args []string) (any, error) {
	if len(args) == 0 {
		return nil, usagef("knowledge requires put, search, sessions, summary, share or delete")
	}
	op := args[0]
	fs := newFlagSet("knowledge " + op)
	scope := fs.String("scope", "", "private, project or shared")
	var id, source, path, approval, query string
	var expect int64
	switch op {
	case "summary":
		fs.StringVar(&source, "mission", "", "consuming mission")
		fallthrough
	case "search", "sessions":
		fs.StringVar(&query, "query", "", "search terms")
	case "put", "share", "delete":
		fs.StringVar(&id, "id", "", "note identifier")
		fs.Int64Var(&expect, "expect", -1, "expected note revision")
		if op == "put" {
			fs.StringVar(&source, "mission", "", "source mission")
			fs.StringVar(&path, "file", "", "UTF-8 note")
		}
		if op == "share" {
			fs.StringVar(&approval, "approve", "", "reviewed digest")
		}
	default:
		return nil, usagef("unknown knowledge operation")
	}
	if err := parseFlags(fs, args[1:]); err != nil {
		return nil, err
	}
	read := op == "search" || op == "sessions" || op == "summary"
	if op == "summary" && (!mission.ValidID(source) || strings.TrimSpace(query) == "") {
		return nil, usagef("summary requires --mission and --query")
	}
	if op == "sessions" && strings.TrimSpace(query) == "" {
		return nil, usagef("sessions requires --query")
	}
	if *scope != "project" && *scope != "private" && !(read && *scope == "shared") {
		return nil, usagef("invalid or missing --scope")
	}
	if !read && (!mission.ValidID(id) || expect < 0 || (op != "put" && expect == 0)) {
		return nil, usagef("invalid --id or --expect")
	}
	if op == "share" && approval == "" {
		return nil, usagef("share requires --approve")
	}
	var body []byte
	if op == "put" {
		if !mission.ValidID(source) || path == "" {
			return nil, usagef("put requires --mission and --file")
		}
		f, err := os.Open(path)
		if err != nil {
			return nil, failf("note", err)
		}
		defer f.Close()
		body, err = io.ReadAll(io.LimitReader(f, 8193))
		if err != nil {
			return nil, failf("note", err)
		}
		if len(body) > 8192 || !utf8.Valid(body) || strings.TrimSpace(string(body)) == "" {
			return nil, usagef("expected nonempty UTF-8 text up to 8192 bytes")
		}
	}
	ctx := context.Background()
	return withStore(open, func(st store.Store) (any, error) {
		switch op {
		case "summary":
			s, err := st.SummarizeSessions(ctx, *scope, query, source)
			if err != nil {
				return nil, storeError(err)
			}
			return s, nil
		case "sessions":
			hits, err := st.SearchSessions(ctx, *scope, query, "")
			if err != nil {
				return nil, storeError(err)
			}
			return map[string]any{"matches": hits}, nil
		case "search":
			notes, err := st.SearchNotes(ctx, *scope, query)
			if err != nil {
				return nil, storeError(err)
			}
			return map[string]any{"notes": notes}, nil
		case "put":
			note, err := st.PutNote(ctx, store.Note{Scope: *scope, ID: id, Mission: source, Body: string(body)}, expect)
			if err != nil {
				return nil, storeError(err)
			}
			return note, nil
		default:
			if err := st.ChangeNote(ctx, *scope, id, expect, op, approval); err != nil {
				return nil, storeError(err)
			}
			return map[string]any{"action": op, "id": id, "scope": *scope}, nil
		}
	})
}
