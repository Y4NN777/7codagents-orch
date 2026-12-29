// Package policy evaluates exact grants for local, single-operator missions.
package policy

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	Operator   = "operator"
	Controller = "controller"
	Worker     = "worker"
	Launch     = "launch"
	Verify     = "verify"
	Review     = "approve"
	Delegate   = "delegate"
	Invoke     = "invoke"
	Allow      = "allow"
	Deny       = "deny"
	Approve    = "approve"
	Prefix     = "policy:v1:"
)

var ErrDenied = errors.New("policy denied")

type Profile struct {
	Version          int    `json:"version"`
	MaxAttempts      int    `json:"max_attempts"`
	TimeoutSeconds   int    `json:"timeout_seconds"`
	WorkspaceRoot    string `json:"workspace_root"`
	RequireIsolation bool   `json:"require_isolation,omitempty"`
	NoNetwork        bool   `json:"no_network,omitempty"`
	AllowUnknownCost bool   `json:"allow_unknown_cost,omitempty"`
	Rules            []Rule `json:"rules"`
}
type Rule struct {
	Actor    string `json:"actor"`
	Action   string `json:"action"`
	Resource string `json:"resource"`
	Effect   string `json:"effect"`
}
type Request struct {
	Graph                            string `json:"graph,omitempty"`
	Parallel                         int    `json:"parallel,omitempty"`
	Actor, Action, Resource, Mission string
	Revision                         int64
	Workspace, Input, Subject        string
	Attempt                          int
	Timeout                          time.Duration
	Isolated                         bool
	Authorization                    string `json:"-"`
}
type Decision struct {
	Effect, Digest string
}

// Reject ambiguity before decoding into structs (encoding/json folds case
// and replaces earlier occurrences of duplicate keys).
func unique(d *json.Decoder, depth int, mixedCase bool) error {
	if depth > 4 {
		return errors.New("invalid nesting")
	}
	t, err := d.Token()
	if err != nil {
		return err
	}
	if t == nil {
		return errors.New("null field")
	}
	if t != json.Delim('{') && t != json.Delim('[') {
		return nil
	}
	seen := map[string]bool{}
	for d.More() {
		if t == json.Delim('{') {
			k, err := d.Token()
			if err != nil {
				return err
			}
			key, ok := k.(string)
			if mixedCase {
				if strings.Trim(key, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ_") != "" {
					return errors.New("invalid field")
				}
				key = strings.ToLower(key)
			}
			if !ok || seen[key] || strings.Trim(key, "abcdefghijklmnopqrstuvwxyz_") != "" {
				return errors.New("duplicate or invalid field")
			}
			seen[key] = true
		}
		if err := unique(d, depth+1, mixedCase); err != nil {
			return err
		}
	}
	_, err = d.Token()
	return err
}

// DecodeContract rejects ambiguous keys, nulls and unknown fields in
// shallow, lower-case policy and tool contracts.
func DecodeContract(data []byte, target any) error {
	return decodeContract(data, target, false)
}

// DecodeLegacyContract accepts ASCII field names emitted by older Go
// serializers. Reject duplicate keys even when their casing differs.
// New policy and tool formats should use DecodeContract.
func DecodeLegacyContract(data []byte, target any) error {
	return decodeContract(data, target, true)
}

func decodeContract(data []byte, target any, mixedCase bool) error {
	if !utf8.Valid(data) || !json.Valid(data) {
		return errors.New("invalid JSON")
	}
	if err := unique(json.NewDecoder(bytes.NewReader(data)), 0, mixedCase); err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	return d.Decode(target)
}

func Parse(data []byte) (Profile, error) {
	var p Profile
	if len(data) > 65536 {
		return Profile{}, errors.New("invalid policy size")
	}
	if err := DecodeContract(data, &p); err != nil {
		return Profile{}, err
	}
	if p.Version != 1 || p.MaxAttempts < 1 || p.TimeoutSeconds < 1 || p.TimeoutSeconds > 86400 || !filepath.IsAbs(p.WorkspaceRoot) || filepath.Clean(p.WorkspaceRoot) != p.WorkspaceRoot || len(p.Rules) == 0 {
		return Profile{}, errors.New("invalid version, limits, workspace root or rules")
	}
	for _, r := range p.Rules {
		if r.Resource == "" || (r.Effect != Allow && r.Effect != Deny && r.Effect != Approve) {
			return Profile{}, errors.New("invalid resource or effect")
		}
		switch r.Action {
		case Launch, Verify, Review:
			if r.Actor != Operator || (r.Effect == Approve && r.Action != Launch) {
				return Profile{}, errors.New("operator rule requires explicit allow/deny for review")
			}
		case Invoke, Delegate:
			if r.Actor != Controller || r.Effect == Approve {
				return Profile{}, errors.New("invalid controller rule")
			}
		default:
			return Profile{}, errors.New("unknown action")
		}
	}
	return p, nil
}

// Bind snapshots a policy into the immutable goal. The local OS account is
// the principal. An approval digest identifies an action, not a credential.
func (p Profile) Bind() string {
	b, _ := json.Marshal(p)
	return fmt.Sprintf("%s%d:%s", Prefix, os.Geteuid(), b)
}
func Load(constraints []string) (*Profile, error) {
	var out *Profile
	prefix := fmt.Sprintf("%s%d:", Prefix, os.Geteuid())
	for _, c := range constraints {
		if !strings.HasPrefix(c, "policy:") {
			continue
		}
		if out != nil || !strings.HasPrefix(c, prefix) {
			return nil, ErrDenied
		}
		p, err := Parse([]byte(strings.TrimPrefix(c, prefix)))
		if err != nil {
			return nil, ErrDenied
		}
		out = &p
	}
	return out, nil
}

func (p Profile) Decide(r Request) Decision {
	denied := Decision{Effect: Deny}
	if r.Mission == "" || r.Revision < 1 || r.Attempt < 1 || r.Attempt > p.MaxAttempts || filepath.Clean(r.Workspace) != r.Workspace || !strings.HasPrefix(r.Workspace, strings.TrimSuffix(p.WorkspaceRoot, "/")+string(os.PathSeparator)) {
		return denied
	}
	switch r.Action {
	case Launch, Invoke, Delegate:
		if r.Timeout <= 0 || r.Timeout > time.Duration(p.TimeoutSeconds)*time.Second || r.Input == "" || r.Subject == "" || p.RequireIsolation && !r.Isolated {
			return denied
		}
		if r.Action == Launch {
			if p.NoNetwork && r.Resource != "fake" && r.Resource != "mixed" && r.Resource != "batch" {
				return denied
			}
			if (r.Resource == "codex" || r.Resource == "claude-code") && !p.AllowUnknownCost {
				return denied
			}
		}
	case Verify, Review:
	default:
		return denied
	}
	effect := ""
	for _, rule := range p.Rules {
		if rule.Actor != r.Actor || rule.Action != r.Action || rule.Resource != r.Resource {
			continue
		}
		if rule.Effect == Deny {
			return denied
		}
		if effect != Approve {
			effect = rule.Effect
		}
	}
	if effect == "" {
		return denied
	}
	data, _ := json.Marshal([]any{p, r})
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	if effect == Approve && r.Authorization == digest {
		effect = Allow
	}
	return Decision{Effect: effect, Digest: digest}
}
