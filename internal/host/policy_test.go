package host

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func sha(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func TestPayloadPolicyDefaultsDigestContentRecursively(t *testing.T) {
	policy := PayloadPolicy{}
	if err := policy.Validate(); err != nil {
		t.Fatal(err)
	}
	input := map[string]any{
		"stream": "assistant",
		"text":   "secret text",
		"input":  map[string]any{"command": "cat ~/.ssh/id_rsa"},
		"nested": map[string]any{"error": "password=hunter2", "count": 2},
		"items": []any{
			map[string]any{"output": "tool output", "keep": "metadata"},
		},
		"argv": []string{"claude", "--token", "secret-arg"},
	}
	out := policy.Sanitize(input)

	encoded, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"secret text", "cat ~/.ssh", "hunter2", "tool output", "secret-arg", "password"} {
		if strings.Contains(string(encoded), secret) {
			t.Fatalf("digest payload leaked %q: %s", secret, encoded)
		}
	}
	for key, value := range map[string]string{
		"text": "secret text",
		"argv": `["claude","--token","secret-arg"]`,
	} {
		if out[key+"_bytes"] == nil || out[key+"_sha256"] != sha(value) {
			t.Errorf("%s digest = %v / %v", key, out[key+"_bytes"], out[key+"_sha256"])
		}
		if _, present := out[key]; present {
			t.Errorf("%s retained verbatim", key)
		}
	}
	nested := out["nested"].(map[string]any)
	if nested["error"] != nil || nested["error_bytes"] == nil || nested["error_sha256"] == nil {
		t.Errorf("nested error not digested: %v", nested)
	}
	if nested["count"] != 2 {
		t.Errorf("non-content nested value changed: %v", nested)
	}
	items := out["items"].([]any)
	item := items[0].(map[string]any)
	if item["output"] != nil || item["output_bytes"] == nil || item["keep"] != "metadata" {
		t.Errorf("slice item not digested: %v", item)
	}
	if out["stream"] != "assistant" {
		t.Errorf("stream metadata changed: %v", out["stream"])
	}
	// Sanitize never mutates its input.
	if input["text"] != "secret text" {
		t.Fatalf("input mutated: %v", input)
	}
}

func TestPayloadPolicyRawIsBoundedAndFallsBackToDigest(t *testing.T) {
	input := map[string]any{
		"text":   strings.Repeat("A", 5000),
		"stream": "assistant",
	}
	// Raw mode keeps small content verbatim.
	small := PayloadPolicy{Content: ContentRaw, MaxPayloadBytes: 6000 * 2}.Sanitize(map[string]any{
		"text":   strings.Repeat("A", 100),
		"stream": "assistant",
	})
	if small["text"] != strings.Repeat("A", 100) {
		t.Fatalf("small raw payload did not preserve text: %v", small)
	}
	// A string over the per-value cap is digested even when the total fits.
	medium := PayloadPolicy{Content: ContentRaw, MaxPayloadBytes: 64 * 1024}.Sanitize(input)
	if _, present := medium["text"]; present {
		t.Fatalf("oversized string retained: %v", medium)
	}
	if medium["text_bytes"] != 5000 || medium["text_sha256"] != sha(strings.Repeat("A", 5000)) {
		t.Fatalf("oversized string digest = %v", medium)
	}
	// Raw content that fits the string cap but not the payload cap is
	// downgraded to digests rather than truncating or exceeding the cap.
	raw := PayloadPolicy{Content: ContentRaw, MaxPayloadBytes: 1024}.Sanitize(map[string]any{
		"text":   strings.Repeat("B", 900),
		"stream": "stdout",
		"output": strings.Repeat("C", 400),
	})
	encoded, _ := json.Marshal(raw)
	if len(encoded) > 1024 {
		t.Fatalf("sanitized payload %d bytes exceeds cap: %s", len(encoded), encoded)
	}
	if _, present := raw["text"]; present {
		t.Fatalf("oversized raw payload kept text: %v", raw)
	}
	if raw["text_bytes"] != 900 || raw["output"] != nil || raw["output_bytes"] != 400 {
		t.Fatalf("raw overflow not digested: %v", raw)
	}
}

func TestPayloadPolicyOversizedSummaryKeepsOnlySafeControlFields(t *testing.T) {
	input := map[string]any{
		"text":      strings.Repeat("secret", 1000),
		"outcome":   "failed",
		"exit_code": 7,
		"signal":    0,
		"bad":       strings.Repeat("Z", 5000),
		"extra":     map[string]any{"text": "still secret"},
	}
	// Even after content fields are digested, enough distinct non-content
	// fields to exceed the cap must collapse to the summary.
	for i := 0; i < 20; i++ {
		input[fmt.Sprintf("field%02d", i)] = strings.Repeat("X", 100)
	}
	policy := PayloadPolicy{Content: ContentDigest, MaxPayloadBytes: 1024}
	out := policy.Sanitize(input)
	encoded, _ := json.Marshal(out)
	if len(encoded) > 1024 {
		t.Fatalf("summary %d bytes exceeds cap: %s", len(encoded), encoded)
	}
	if out["payload_omitted"] != true {
		t.Fatalf("payload not summarized: %v", out)
	}
	if out["outcome"] != "failed" || out["exit_code"] != 7 {
		t.Fatalf("safe control fields lost: %v", out)
	}
	if out["payload_bytes"] == nil || out["payload_sha256"] == nil {
		t.Fatalf("summary missing size/digest: %v", out)
	}
	for _, forbidden := range []string{"text", "bad", "extra", "secret"} {
		if _, present := out[forbidden]; present {
			t.Errorf("summary kept %q: %v", forbidden, out)
		}
		if strings.Contains(string(encoded), forbidden) {
			t.Errorf("summary contains %q: %s", forbidden, encoded)
		}
	}
}

func TestPayloadPolicyValidation(t *testing.T) {
	for name, policy := range map[string]PayloadPolicy{
		"unknown content": {Content: "raw-everything"},
		"neg max":         {MaxPayloadBytes: -1},
		"too small":       {MaxPayloadBytes: 1023},
		"too large":       {MaxPayloadBytes: MaxPayloadBytesLimit + 1},
	} {
		if err := policy.Validate(); !errors.Is(err, ErrInvalidSpec) {
			t.Errorf("%s: error = %v, want ErrInvalidSpec", name, err)
		}
	}
	if err := (PayloadPolicy{Content: ContentRaw, MaxPayloadBytes: 1024}).Validate(); err != nil {
		t.Fatalf("valid policy rejected: %v", err)
	}
	if out := (PayloadPolicy{}).Sanitize(nil); out == nil || len(out) != 0 {
		t.Fatalf("nil payload sanitized to %v", out)
	}
}
