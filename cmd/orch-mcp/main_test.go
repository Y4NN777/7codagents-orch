package main

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/mediation"
	"github.com/Y4NN777/7codagents-orch/internal/provider"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type fixture struct{ used atomic.Bool }

func (f *fixture) Tools(context.Context) []string {
	if f.used.Load() {
		return nil
	}
	return []string{provider.Digest}
}
func (f *fixture) Invoke(_ context.Context, tool, input string) (mediation.Output, error) {
	if tool != provider.Digest || input != "ok" || f.used.Swap(true) {
		return mediation.Output{}, mediation.ErrDenied
	}
	return mediation.Output{Value: "checked", Operation: "S"}, nil
}
func TestMCP(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	f := new(fixture)
	server := newServer(f)
	client := mcp.NewClient(&mcp.Implementation{Name: "fixture", Version: "1"}, nil)
	a, b := mcp.NewInMemoryTransports()
	ss, e := server.Connect(ctx, a, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer ss.Close()
	cs, e := client.Connect(ctx, b, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer cs.Close()
	list, e := cs.ListTools(ctx, nil)
	if e != nil || len(list.Tools) != 1 || list.Tools[0].Name != "direct_sha256" {
		t.Fatal(list, e)
	}
	call := func(name string, args map[string]any) bool {
		r, e := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		return e == nil && !r.IsError
	}
	if call("delegate_uppercase", map[string]any{"input": "ok"}) || call("direct_sha256", map[string]any{"input": "ok", "session": "other"}) || f.used.Load() {
		t.Fatal("unpermitted invocation")
	}
	if !call("direct_sha256", map[string]any{"input": "ok"}) || call("direct_sha256", map[string]any{"input": "ok"}) {
		t.Fatal("incorrect replay handling")
	}
	list, e = cs.ListTools(ctx, nil)
	if e != nil || len(list.Tools) != 0 {
		t.Fatal("stale discovery", list, e)
	}
}

type browserFixture struct{ fixture }

func (f *browserFixture) Tools(context.Context) []string { return []string{"browser.capture"} }
func TestBrowserDiscovery(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	server := newServer(&browserFixture{})
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	a, b := mcp.NewInMemoryTransports()
	ss, e := server.Connect(ctx, a, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer ss.Close()
	cs, e := client.Connect(ctx, b, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer cs.Close()
	list, e := cs.ListTools(ctx, nil)
	if e != nil || len(list.Tools) != 1 || list.Tools[0].Name != "browser_capture" {
		t.Fatal(list, e)
	}
}
