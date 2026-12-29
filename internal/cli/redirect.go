package cli

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

func redirectHash(text string) string { return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(text))) }

func missionRedirect(open storeOpener, args []string) (any, error) {
	fs := newFlagSet("mission redirect")
	id := fs.String("id", "", "mission identifier")
	run := fs.String("run", "", "current or last successful native run")
	compiled := fs.String("context-digest", "", "reviewed context preview digest")
	file := fs.String("prompt-file", "", "reviewed next prompt")
	history := fs.Bool("history", false, "list redirect decisions")
	withdraw := fs.Int64("withdraw", 0, "pending redirect identifier")
	if err := parseFlags(fs, args); err != nil {
		return nil, err
	}
	query := *history && fs.NFlag() == 2
	cancel := *withdraw > 0 && fs.NFlag() == 2
	queue := *run != "" && (*file != "" || *compiled != "") && fs.NFlag() == 3
	if !mission.ValidID(*id) || !(query || cancel || queue) {
		return nil, usagef("redirect needs --id and one of --history, --withdraw ID or --run RUN with --prompt-file FILE or --context-digest DIGEST")
	}
	var digest string
	if *compiled != "" {
		digest = "context:" + *compiled
	}
	if *file != "" {
		text, err := readNativePrompt("", *file)
		if err != nil {
			return nil, err
		}
		if !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
			return nil, usagef("redirect requires UTF-8 text without NUL")
		}
		digest = redirectHash(text)
	}
	return withStore(open, func(st store.Store) (any, error) {
		ctx := context.Background()
		if *history {
			if _, err := st.LoadMission(ctx, *id); err != nil {
				return nil, storeError(err)
			}
			entries, err := st.Redirects(ctx, *id)
			if err != nil {
				return nil, storeError(err)
			}
			return map[string]any{"redirects": entries}, nil
		}
		if *withdraw != 0 {
			if err := st.WithdrawRedirect(ctx, *id, *withdraw); err != nil {
				return nil, storeError(err)
			}
			return map[string]any{"id": *withdraw, "state": "withdrawn", "mission_id": *id}, nil
		}
		r, err := st.QueueRedirect(ctx, *id, *run, digest)
		if err != nil {
			return nil, storeError(err)
		}
		return r, nil
	})
}
