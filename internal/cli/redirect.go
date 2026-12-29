package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/Y4NN777/7codagents-orch/internal/delivery"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

func redirectHash(text string) string { return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(text))) }

func missionRedirect(open storeOpener, args []string) (any, error) {
	fs := newFlagSet("mission redirect")
	plan := fs.Bool("plan", false, "prepare a single-use redirect grant fragment")
	remote := fs.String("remote", "", "peer redirect grant file")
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
	queue := *run != "" && ((*file != "") != (*compiled != "")) && (fs.NFlag() == 3 || fs.NFlag() == 4 && (*plan || *remote != ""))
	if !mission.ValidID(*id) || !(query || cancel || queue) {
		return nil, usagef("redirect needs --id and one of --history, --withdraw ID or --run RUN with --prompt-file FILE or --context-digest DIGEST")
	}
	var digest string
	if *compiled != "" {
		raw, err := hex.DecodeString(strings.TrimPrefix(*compiled, "sha256:"))
		if err != nil || len(raw) != 32 || *compiled != "sha256:"+hex.EncodeToString(raw) {
			return nil, usagef("invalid context digest")
		}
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
	if *remote != "" {
		c, err := delivery.Load(*remote)
		if err != nil || c.Redirect == nil || c.Redirect.Mission != *id || c.Redirect.Run != *run || c.Redirect.Digest != digest {
			return nil, deliveryError(delivery.ErrDenied)
		}
		r, err := c.SendRedirect(context.Background(), *remote)
		if err != nil {
			return nil, deliveryError(err)
		}
		return r, nil
	}
	return withStore(open, func(st store.Store) (any, error) {
		ctx := context.Background()
		if *plan {
			turns, err := st.NativeTurns(ctx, *id)
			if err != nil {
				return nil, storeError(err)
			}
			if len(turns) == 0 || turns[len(turns)-1].RunID != *run {
				return nil, storeError(store.ErrRedirect)
			}
			entries, err := st.Redirects(ctx, *id)
			if err != nil {
				return nil, storeError(err)
			}
			p := store.RedirectPlan{Mission: *id, Run: *run, Digest: digest, Operation: turns[len(turns)-1].Operation}
			if len(entries) > 0 {
				last := entries[len(entries)-1]
				if last.State == "pending" {
					return nil, storeError(store.ErrRedirect)
				}
				p.After = last.ID
			}
			return map[string]any{"mode": "redirect", "sessions": []string{*id}, "contract_digest": delivery.RedirectContract(p), "redirect": p}, nil
		}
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
