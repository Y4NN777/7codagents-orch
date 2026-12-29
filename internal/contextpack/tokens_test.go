package contextpack

import (
	"errors"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"strings"
	"testing"
)

func TestTokens(t *testing.T) {
	m := mission.Mission{ID: "M", Revision: 2, Goal: sample().Goal}
	o := Options{Scope: "project", Format: "auto", Budget: 65536, Tokens: TokenBudget{Model: "gpt-5.6-luna", Window: 300, Used: 100, Reserve: 80}}
	n := []store.Note{{ID: "N", Scope: "project", Body: strings.Repeat(" hello", 200)}}
	r, e := Compile(m, n, o)
	if e != nil || r.TokenLimit != 120 || r.Tokens <= 0 || r.Tokens > 120 || len(r.Sources) != 0 || r.Encoding != "o200k_base" {
		t.Fatal(r, e)
	}
	o.Tokens.Model = "claude-haiku-4-5-20251001"
	o.Tokens.Encoding = "cl100k_base"
	o.Tokens.Window = 1000
	r, e = Compile(m, n, o)
	if e != nil || r.Encoding != "cl100k_base" || len(r.Sources) != 1 {
		t.Fatal(r, e)
	}
	o.Tokens.Used = 920
	if _, e = Compile(m, n, o); !errors.Is(e, ErrBudget) {
		t.Fatal(e)
	}
	o.Tokens.Used = -1
	if _, e = Compile(m, n, o); e == nil {
		t.Fatal("negative usage")
	}
	o.Tokens = TokenBudget{Model: "unknown", Window: 100}
	if _, e = Compile(m, n, o); e == nil {
		t.Fatal("unmapped model")
	}
}
