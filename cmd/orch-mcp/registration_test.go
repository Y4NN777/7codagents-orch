package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Exercise the installed clients with fresh profiles and network namespaces.
// Discovery must work without a model request, a login, or a tool invocation.
func TestHostRegistration(t *testing.T) {
	if os.Getenv("ORCH_VERIFY_HOST_MCP") != "1" {
		t.Skip("requires installed Claude Code and Codex")
	}
	bin := os.Getenv("ORCH_MCP_BINARY")
	if !filepath.IsAbs(bin) {
		t.Fatal("absolute ORCH_MCP_BINARY required")
	}
	for _, host := range []string{"claude-code", "codex"} {
		t.Run(host, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
			defer cancel()
			root := t.TempDir()
			db, state, grant, script := grantFixture(t, ctx, root, host)
			dir, err := os.MkdirTemp("/tmp", "orch-reg-")
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(dir)
			socket := filepath.Join(dir, "service.sock")
			broker := exec.CommandContext(ctx, bin, "--db", state, "--grant", grant, "--provider", script, "--listen", socket)
			broker.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + root}
			if err := broker.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { broker.Process.Kill(); broker.Wait() }()
			for i := 0; i < 100; i++ {
				if _, err := os.Stat(socket); err == nil {
					break
				}
				time.Sleep(20 * time.Millisecond)
			}
			if _, err := os.Stat(socket); err != nil {
				t.Fatal(err)
			}
			home := t.TempDir()
			for _, sub := range []string{".claude", ".codex"} {
				if err := os.Mkdir(filepath.Join(home, sub), 0700); err != nil {
					t.Fatal(err)
				}
			}
			exe, err := exec.LookPath(strings.TrimSuffix(host, "-code"))
			if err != nil {
				t.Fatal(err)
			}
			command := func(args ...string) *exec.Cmd {
				cmd := exec.CommandContext(ctx, "/usr/bin/unshare", append([]string{"-Urn", exe}, args...)...)
				cmd.Dir = home
				cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + home, "CODEX_HOME=" + home + "/.codex", "CLAUDE_CONFIG_DIR=" + home + "/.claude", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1"}
				cmd.WaitDelay = time.Second
				return cmd
			}
			run := func(args ...string) string {
				t.Helper()
				out, err := command(args...).CombinedOutput()
				if err != nil {
					t.Fatalf("%v: %v %.500s", args, err, out)
				}
				return string(out)
			}
			t.Log(strings.TrimSpace(run("--version")))
			run("mcp", "add", "orch-test", "--", bin, "--connect", socket)
			if host == "claude-code" {
				out := run("mcp", "list")
				connected := false
				for line := range strings.SplitSeq(out, "\n") {
					if strings.Contains(line, "orch-test:") && strings.Contains(line, "Connected") {
						connected = true
					}
				}
				if !connected {
					t.Fatalf("registration: %.500s", out)
				}
			} else {
				checkCodexDiscovery(t, command("app-server"))
			}
			for _, id := range []string{"test.1", "test.2"} {
				if d, err := db.Dispatch(ctx, id); err != nil || d.State != "scheduled" || d.Budget == nil || d.Budget.Remaining != 2 {
					t.Fatal("expected untouched grant", id, d, err)
				}
			}
		})
	}
}

func checkCodexDiscovery(t *testing.T, cmd *exec.Cmd) {
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { input.Close(); cmd.Process.Kill(); cmd.Wait() }()
	scan := bufio.NewScanner(output)
	scan.Buffer(make([]byte, 4096), 1<<20)
	send := func(line string) {
		if _, err := fmt.Fprintln(input, line); err != nil {
			t.Fatal(err)
		}
	}
	send(`{"id":1,"method":"initialize","params":{"clientInfo":{"name":"orch-test","version":"1.0.0"}}}`)
	for scan.Scan() {
		var r struct {
			ID     int
			Error  json.RawMessage
			Result struct {
				Data []struct {
					Name  string
					Tools map[string]json.RawMessage
				}
			}
		}
		if err := json.Unmarshal(scan.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		if r.Error != nil {
			t.Fatalf("app server error %.300s", r.Error)
		}
		switch r.ID {
		case 1:
			send(`{"method":"initialized"}`)
			send(`{"id":2,"method":"mcpServerStatus/list","params":{"serverName":"orch-test"}}`)
		case 2:
			for _, server := range r.Result.Data {
				if server.Name == "orch-test" && len(server.Tools) == 2 && server.Tools["delegate_uppercase"] != nil && server.Tools["direct_sha256"] != nil {
					return
				}
			}
			t.Fatalf("unexpected inventory %.500s", scan.Bytes())
		}
	}
	t.Fatal("no inventory", scan.Err())
}
