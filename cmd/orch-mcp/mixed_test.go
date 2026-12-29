//go:build agentzero

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/mediation"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/policy"
	"github.com/Y4NN777/7codagents-orch/internal/store/sqlite"
	"github.com/Y4NN777/7codagents-orch/providers/agentzero"
	bridge "github.com/Y4NN777/7orchbridge/sdk/go"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Only the native endpoint is simulated. The SDK, adapter, MCP server,
// mediation policy and SQLite reservations are the production implementations.
func TestMixedAgentZero(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	root := t.TempDir()
	sockDir, e := os.MkdirTemp("/tmp", "mixed-")
	if e != nil {
		t.Fatal(e)
	}
	defer os.Remove(sockDir)
	socket := filepath.Join(sockDir, "fixture.sock")
	l, e := net.Listen("unix", socket)
	if e != nil {
		t.Fatal(e)
	}
	session := bridge.Session{Version: 1, ID: strings.Repeat("a", 32), Generation: strings.Repeat("b", 64), Instance: "lab", Grant: "pair", Assignment: "task", Mission: "M", Agent: "codex", Revision: 2, Bound: true, Delegation: true, Expires: time.Now().Unix() + 180}
	sum := func(data string) string { return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(data))) }
	prompt, page := `{"message":"Review"}`, `{"label":"Page"}`
	var delegated, captured atomic.Int32
	server := http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out := json.NewEncoder(w)
		switch r.URL.Path {
		case "/v1/sessions/current":
			out.Encode(session)
		case "/v1/delegations":
			var req bridge.DelegateRequest
			if json.NewDecoder(r.Body).Decode(&req) != nil || !req.Valid() || req.Session != session.ID || req.Operation != "pair.1" || req.Message != "Review" {
				w.WriteHeader(403)
				return
			}
			delegated.Add(1)
			reply := "not mission evidence"
			out.Encode(bridge.DelegateResult{Version: 1, Session: session.ID, ID: req.Operation, Revision: 2, Input: sum(prompt), State: "completed", Response: reply, Digest: sum(reply), Size: len(reply), MIME: "text/plain; charset=utf-8"})
		case "/v1/operations":
			var req bridge.CaptureRequest
			if json.NewDecoder(r.Body).Decode(&req) != nil || !req.Valid() || req.Session != session.ID || req.Operation != "pair.2" || req.Label != "Page" {
				w.WriteHeader(403)
				return
			}
			captured.Add(1)
			img := image.NewGray(image.Rect(0, 0, 512, 32))
			marker := sha256.Sum256([]byte(req.Label))
			for x := 0; x < 512; x++ {
				if marker[x/128]&(128>>((x/16)%8)) != 0 {
					for y := 0; y < 32; y++ {
						img.SetGray(x, y, color.Gray{255})
					}
				}
			}
			var buf bytes.Buffer
			if jpeg.Encode(&buf, img, nil) != nil {
				w.WriteHeader(500)
				return
			}
			out.Encode(bridge.CaptureResult{Version: 1, Session: session.ID, ID: req.Operation, Revision: 2, Input: sum(page), State: "completed", Digest: sum(buf.String()), Size: buf.Len(), MIME: "image/jpeg", Data: buf.Bytes()})
		default:
			w.WriteHeader(404)
		}
	})}
	go server.Serve(l)
	defer server.Close()
	a, e := agentzero.Connect(ctx, socket, "lab", session.Generation)
	if e != nil {
		t.Fatal(e)
	}
	db, e := sqlite.Open(filepath.Join(root, "db"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	p := policy.Profile{Version: 1, MaxAttempts: 1, TimeoutSeconds: 20, RequireIsolation: true, WorkspaceRoot: root, Rules: []policy.Rule{
		{Actor: policy.Controller, Action: policy.Delegate, Resource: "agent.delegate@" + a.Fingerprint(), Effect: policy.Allow},
		{Actor: policy.Controller, Action: policy.Invoke, Resource: "browser.capture@" + a.Fingerprint(), Effect: policy.Allow},
	}}
	m, e := mission.New("M", mission.Goal{Statement: "Mixed fixture", Criteria: []mission.Criterion{{ID: "C", Statement: "independent evidence", Mandatory: true}}, Constraints: []string{p.Bind()}}, time.Now())
	if e != nil {
		t.Fatal(e)
	}
	if _, e = db.CreateMission(ctx, m); e != nil {
		t.Fatal(e)
	}
	if _, _, e = db.Transition(ctx, "M", 1, mission.Ready, "", time.Now()); e != nil {
		t.Fatal(e)
	}
	g := mediation.Grant{Version: 1, ID: "pair", Mission: "M", Revision: 2, Host: "codex", Assignment: "task", Expires: time.Unix(session.Expires, 0), Provider: a.Fingerprint(), Budget: 10, Reserve: 5, Calls: []mediation.Call{{Tool: "agent.delegate", Input: sum(prompt)}, {Tool: "browser.capture", Input: sum(page)}}}
	svc, e := mediation.Open(ctx, db, g, a, func() bool { return true })
	if e != nil {
		t.Fatal(e)
	}
	left, right := mcp.NewInMemoryTransports()
	ss, e := newServer(svc).Connect(ctx, left, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer ss.Close()
	cs, e := mcp.NewClient(&mcp.Implementation{Name: "fixture", Version: "1"}, nil).Connect(ctx, right, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer cs.Close()
	call := func(name, value string) string {
		result, e := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: map[string]any{"input": value}})
		if e != nil || result.IsError {
			return ""
		}
		var out mediation.Output
		if json.Unmarshal([]byte(result.Content[0].(*mcp.TextContent).Text), &out) != nil {
			t.Fatal("invalid MCP receipt")
		}
		return out.Value
	}
	list, e := cs.ListTools(ctx, nil)
	if e != nil || len(list.Tools) != 2 {
		t.Fatal("mixed discovery", e)
	}
	if call("agent_delegate", page) != "" || delegated.Load() != 0 {
		t.Fatal("scope bypass")
	}
	value := call("agent_delegate", prompt)
	var reply struct {
		Observation string `json:"untrusted_observation"`
	}
	if json.Unmarshal([]byte(value), &reply) != nil || reply.Observation != "not mission evidence" {
		t.Fatal("missing observation")
	}
	if call("agent_delegate", prompt) != "" || delegated.Load() != 1 {
		t.Fatal("replayed")
	}
	d, e := db.Dispatch(ctx, "pair.1")
	if e != nil || d.Budget == nil || d.Budget.Remaining != 5 {
		t.Fatal("first reservation", e)
	}
	value = call("browser_capture", page)
	data, e := os.ReadFile(filepath.Join(root, "pair.2", "capture.jpg"))
	if e != nil || value != sum(string(data)) || captured.Load() != 1 || delegated.Load() != 1 {
		t.Fatal("capture", e)
	}
	d, e = db.Dispatch(ctx, "pair.2")
	if e != nil || d.Budget == nil || d.Budget.Remaining != 0 {
		t.Fatal("second reservation", e)
	}
	current, e := db.LoadMission(ctx, "M")
	if e != nil || current.State != mission.Ready {
		t.Fatal("unverified mission advanced", e)
	}
}
