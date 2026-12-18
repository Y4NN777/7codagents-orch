package host

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

// Payload/content policy defaults. Host adapters must not emit free-form
// native content (assistant text, tool inputs, stderr, raw records) verbatim
// unless a caller explicitly opts in; even then, every payload is bounded.
const (
	DefaultMaxPayloadBytes = 64 * 1024
	MaxPayloadBytesLimit   = 1 << 20
	maxPayloadStringBytes  = 4 * 1024
)

// ContentPolicy selects how free-form payload content is emitted.
type ContentPolicy string

const (
	// ContentDigest is the default: content values are replaced by their byte
	// count and SHA-256 digest so observations never retain native text.
	ContentDigest ContentPolicy = "digest"
	// ContentRaw retains content verbatim while it fits under MaxPayloadBytes.
	ContentRaw ContentPolicy = "raw"
)

// PayloadPolicy bounds and filters event payloads before delivery. The zero
// value normalizes to digesting content fields with a 64 KiB payload cap.
type PayloadPolicy struct {
	Content         ContentPolicy `json:"content"`
	MaxPayloadBytes int           `json:"max_payload_bytes"`
}

// Normalize fills zero-value defaults without changing explicit values.
func (p PayloadPolicy) Normalize() PayloadPolicy {
	if p.Content == "" {
		p.Content = ContentDigest
	}
	if p.MaxPayloadBytes == 0 {
		p.MaxPayloadBytes = DefaultMaxPayloadBytes
	}
	return p
}

// Validate reports whether p (after normalization) is supported.
func (p PayloadPolicy) Validate() error {
	p = p.Normalize()
	switch p.Content {
	case ContentDigest, ContentRaw:
	default:
		return fmt.Errorf("%w: unsupported content policy %q", ErrInvalidSpec, p.Content)
	}
	if p.MaxPayloadBytes < 1024 || p.MaxPayloadBytes > MaxPayloadBytesLimit {
		return fmt.Errorf("%w: max payload bytes %d out of range [1024,%d]", ErrInvalidSpec, p.MaxPayloadBytes, MaxPayloadBytesLimit)
	}
	return nil
}

// contentKeys are free-form fields never retained under digest mode. The
// comparison is case-insensitive so native variants such as "text" or "Text"
// cannot bypass it.
var contentKeys = map[string]bool{
	"text": true, "line": true, "raw": true, "input": true, "argv": true,
	"prompt": true, "stderr": true, "stdout": true, "message": true,
	"output": true, "error": true, "content": true, "thinking": true,
	"command": true,
}

// safeSummaryFields are top-level control/scalar fields kept when an
// oversized payload must be reduced to a digest summary.
var safeSummaryFields = []string{
	"outcome", "result", "exit_code", "signal", "cancelled", "timed_out",
	"reap_failed", "events_dropped", "spool_failed", "stream", "native_type",
	"subtype", "is_error", "session_id", "model",
}

// Sanitize returns a bounded, detached copy of payload under p.
//
// Digest mode replaces every content-bearing key with <key>_bytes and
// <key>_sha256. Raw mode keeps content only while the encoded payload stays
// within MaxPayloadBytes; an oversized raw payload is downgraded to digests
// and, if still too large, to a small summary carrying only safe control
// fields plus the original size and SHA-256.
func (p PayloadPolicy) Sanitize(payload map[string]any) map[string]any {
	p = p.Normalize()
	if p.MaxPayloadBytes < 1024 {
		p.MaxPayloadBytes = DefaultMaxPayloadBytes
	}
	if payload == nil {
		return map[string]any{}
	}

	out := cloneMap(payload)
	if p.Content == ContentDigest {
		digestContent(out)
	}
	digestLongStrings(out)
	if fitsPayload(out, p.MaxPayloadBytes) {
		return out
	}
	if p.Content == ContentRaw {
		out = cloneMap(payload)
		digestContent(out)
		digestLongStrings(out)
		if fitsPayload(out, p.MaxPayloadBytes) {
			return out
		}
	}
	encoded, err := json.Marshal(out)
	if err != nil {
		encoded = []byte(fmt.Sprint(out))
	}
	sum := sha256.Sum256(encoded)
	summary := map[string]any{
		"payload_omitted": true,
		"payload_bytes":   len(encoded),
		"payload_sha256":  hex.EncodeToString(sum[:]),
	}
	for _, key := range safeSummaryFields {
		value, ok := out[key]
		if !ok {
			continue
		}
		switch v := value.(type) {
		case string:
			if len(v) <= 256 {
				summary[key] = v
			}
		case bool, int, int64, float64:
			summary[key] = value
		}
	}
	return summary
}

func fitsPayload(payload map[string]any, limit int) bool {
	encoded, err := json.Marshal(payload)
	return err == nil && len(encoded) <= limit
}

// digestContent rewrites content fields recursively. Other maps and slices
// are traversed so nested provider payloads cannot hide free-form content.
func digestContent(value map[string]any) {
	for key, item := range value {
		if contentKeys[strings.ToLower(key)] {
			data, err := encodeContent(item)
			if err != nil {
				data = []byte(fmt.Sprint(item))
			}
			delete(value, key)
			recordDigest(value, key, data)
			continue
		}
		digestNested(item)
	}
}

func digestNested(value any) {
	switch v := value.(type) {
	case map[string]any:
		digestContent(v)
	case []any:
		for _, item := range v {
			digestNested(item)
		}
	case []map[string]any:
		for _, item := range v {
			digestContent(item)
		}
	}
}

func digestLongStrings(value map[string]any) {
	for key, item := range value {
		switch v := item.(type) {
		case string:
			if len(v) > maxPayloadStringBytes {
				delete(value, key)
				recordDigest(value, key, []byte(v))
			}
		case map[string]any:
			digestLongStrings(v)
		case []any:
			digestLongStringsSlice(v)
		case []map[string]any:
			for _, nested := range v {
				digestLongStrings(nested)
			}
		}
	}
}

func digestLongStringsSlice(items []any) {
	for _, item := range items {
		switch v := item.(type) {
		case map[string]any:
			digestLongStrings(v)
		case []any:
			digestLongStringsSlice(v)
		}
	}
}

func recordDigest(out map[string]any, key string, data []byte) {
	sum := sha256.Sum256(data)
	out[key+"_bytes"] = len(data)
	out[key+"_sha256"] = hex.EncodeToString(sum[:])
}

func encodeContent(v any) ([]byte, error) {
	switch value := v.(type) {
	case string:
		return []byte(value), nil
	case []byte:
		return append([]byte(nil), value...), nil
	case json.RawMessage:
		return append([]byte(nil), value...), nil
	default:
		return json.Marshal(value)
	}
}

func cloneMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for key, value := range in {
		out[key] = cloneValue(value)
	}
	return out
}

func cloneSlice(in []any) []any {
	out := make([]any, len(in))
	for i, value := range in {
		out[i] = cloneValue(value)
	}
	return out
}

func cloneValue(value any) any {
	switch v := value.(type) {
	case map[string]any:
		return cloneMap(v)
	case []any:
		return cloneSlice(v)
	case []map[string]any:
		out := make([]map[string]any, len(v))
		for i, item := range v {
			out[i] = cloneMap(item)
		}
		return out
	case []string:
		return append([]string(nil), v...)
	case []byte:
		return append([]byte(nil), v...)
	case json.RawMessage:
		return append(json.RawMessage(nil), v...)
	default:
		return value
	}
}
