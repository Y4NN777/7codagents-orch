//go:build nativecheck

package skill

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestOfflineDiscovery uses only CLI initialization and local prompt rendering.
// Do not send user messages, inherit a login or print raw host responses.
func TestOfflineDiscovery(t *testing.T) {
	for _, provider := range []string{"claude", "codex"} {
		t.Run(provider, func(t *testing.T) {
			root, err := os.MkdirTemp("/var/tmp", "orch-skill-")
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(root)
			home := filepath.Join(root, "home")
			project := filepath.Join(root, "project")
			profile := filepath.Join(home, ".agents")
			if provider == "claude" {
				profile = filepath.Join(home, ".claude")
			}
			state := filepath.Join(home, ".codex")
			for _, d := range []string{profile, project, state} {
				if err := os.MkdirAll(d, 0700); err != nil {
					t.Fatal(err)
				}
			}
			const name = "orch-offline-check"
			const body = "Only display the local greeting from this package."
			src := filepath.Join(root, "source", name)
			write(t, src, "SKILL.md", "---\nname: "+name+"\ndescription: Check a deterministic greeting without network.\n---\n"+body+"\n")
			for _, action := range []string{"install", "disable", "enable", "remove"} {
				r := Request{Action: action, Profile: profile, Name: name}
				if action == "install" {
					r.Source = src
				}
				apply(t, r)
				args := []string{"--ro-bind", "/", "/", "--bind", root, root, "--tmpfs", "/tmp", "--dev", "/dev", "--proc", "/proc", "--unshare-net", "--die-with-parent", "--chdir", project, "--", provider}
				input := ""
				if provider == "claude" {
					args = append(args, "--print", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose", "--setting-sources", "user", "--strict-mcp-config")
					input = `{"type":"control_request","request_id":"check","request":{"subtype":"initialize"}}` + "\n"
				} else {
					args = append(args, "debug", "prompt-input", "hello")
				}
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				cmd := exec.CommandContext(ctx, "/usr/bin/bwrap", args...)
				cmd.Env = []string{"HOME=" + home, "CODEX_HOME=" + state, "PATH=" + os.Getenv("PATH"), "LANG=C.UTF-8"}
				cmd.Stdin = strings.NewReader(input)
				out, err := cmd.Output()
				cancel()
				if err != nil {
					t.Fatalf("%s: %v", action, err)
				}
				if bytes.Contains(out, []byte(body)) {
					t.Fatalf("%s: eagerly loaded body", action)
				}
				var found bool
				if provider == "claude" {
					found = listedCommand(t, out, name)
				} else {
					if !json.Valid(out) {
						t.Fatal("invalid Codex prompt input")
					}
					found = bytes.Contains(out, []byte(name))
				}
				if found != (action == "install" || action == "enable") {
					t.Fatalf("%s: discovery=%t", action, found)
				}
			}
		})
	}
}

func listedCommand(t *testing.T, out []byte, name string) bool {
	t.Helper()
	for _, line := range bytes.Split(out, []byte("\n")) {
		var event struct {
			Type     string
			Response struct {
				RequestID string `json:"request_id"`
				Response  struct{ Commands []struct{ Name string } }
			}
		}
		if json.Unmarshal(line, &event) != nil || event.Type != "control_response" || event.Response.RequestID != "check" || event.Response.Response.Commands == nil {
			continue
		}
		for _, command := range event.Response.Response.Commands {
			if command.Name == name {
				return true
			}
		}
		return false
	}
	t.Fatal("missing Claude initialization response")
	return false
}
