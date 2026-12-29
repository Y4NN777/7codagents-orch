package contextpack

import (
	"errors"
	"github.com/tiktoken-go/tokenizer"
)

// TokenBudget describes the operator's model allocation. Encodings are
// local estimates, independent of provider system prompts and billing.
type TokenBudget struct {
	Model, Encoding       string
	Window, Used, Reserve int
}

var ErrTokens = errors.New("invalid model, tokenizer or allocation")

func (b TokenBudget) meter() (func(string) int, string, int, error) {
	if b == (TokenBudget{}) {
		return func(string) int { return 0 }, "", 0, nil
	}
	if b.Model == "" || b.Window < 1 || b.Window > 100000000 || b.Used < 0 || b.Reserve < 0 {
		return nil, "", 0, ErrTokens
	}
	if b.Used >= b.Window || b.Reserve >= b.Window-b.Used {
		return nil, "", 0, ErrBudget
	}
	if b.Encoding == "" {
		switch b.Model {
		case "gpt-5.6-luna", "claude-haiku-4-5-20251001":
			b.Encoding = "o200k_base"
		default:
			return nil, "", 0, ErrTokens
		}
	}
	if b.Encoding != "cl100k_base" && b.Encoding != "o200k_base" {
		return nil, "", 0, ErrTokens
	}
	c, err := tokenizer.Get(tokenizer.Encoding(b.Encoding))
	if err != nil {
		return nil, "", 0, err
	}
	return func(s string) int {
		ids, _, err := c.Encode(s)
		if err != nil {
			return b.Window + 1
		}
		return len(ids)
	}, b.Encoding, b.Window - b.Used - b.Reserve, nil
}
func (r Result) cost() int {
	if r.Encoding != "" {
		return r.Tokens
	}
	return r.Bytes
}
