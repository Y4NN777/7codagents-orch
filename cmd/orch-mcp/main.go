// Command orch-mcp serves only the capabilities of a controller-owned grant.
// Standard output is reserved for MCP frames.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"syscall"

	"github.com/Y4NN777/7codagents-orch/internal/mediation"
	"github.com/Y4NN777/7codagents-orch/internal/policy"
	"github.com/Y4NN777/7codagents-orch/internal/provider"
	"github.com/Y4NN777/7codagents-orch/internal/store/sqlite"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type service interface {
	Tools(context.Context) []string
	Invoke(context.Context, string, string) (mediation.Output, error)
}

func newServer(s service) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "orch", Version: "1.0.0"}, nil)
	names := map[string]string{"agent_delegate": "agent.delegate", "browser_capture": "browser.capture", "direct_sha256": provider.Digest, "delegate_uppercase": provider.Upper}
	for name, tool := range names {
		schema := map[string]any{"type": "object", "properties": map[string]any{"input": map[string]any{"type": "string", "maxLength": 65536}}, "required": []string{"input"}, "additionalProperties": false}
		server.AddTool(&mcp.Tool{Name: name, Description: "Run the approved " + tool + " operation for this assignment.", InputSchema: schema}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			denied := func() (*mcp.CallToolResult, error) {
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "Operation unavailable for this grant."}}}, nil
			}
			var args struct {
				Input *string `json:"input"`
			}
			if len(req.Params.Arguments) > 400000 || policy.DecodeContract(req.Params.Arguments, &args) != nil || args.Input == nil || !slices.Contains(s.Tools(ctx), tool) {
				return denied()
			}
			output, e := s.Invoke(ctx, tool, *args.Input)
			if e != nil {
				return denied()
			}
			b, _ := json.Marshal(output)
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(b)}}}, nil
		})
	}
	server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			result, e := next(ctx, method, req)
			if list, ok := result.(*mcp.ListToolsResult); ok && e == nil {
				allowed := s.Tools(ctx)
				copy := *list
				copy.Tools = []*mcp.Tool{}
				for _, t := range list.Tools {
					if slices.Contains(allowed, names[t.Name]) {
						copy.Tools = append(copy.Tools, t)
					}
				}
				return &copy, nil
			}
			return result, e
		}
	})
	return server
}

func read(path string) ([]byte, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() {
		return nil, mediation.ErrDenied
	}
	b, e := io.ReadAll(io.LimitReader(f, 65537))
	if e != nil || len(b) > 65536 {
		return nil, mediation.ErrDenied
	}
	return b, nil
}

func run(ctx context.Context) error {
	grant := flag.String("grant", "", "absolute grant file")
	path := flag.String("db", "", "absolute controller database")
	script := flag.String("provider", "", "absolute adapter script or native bridge descriptor")
	listen := flag.String("listen", "", "private controller socket")
	connect := flag.String("connect", "", "relay stdio to the controller socket")
	flag.Parse()
	if *connect != "" {
		if flag.NFlag() != 1 || flag.NArg() != 0 {
			return mediation.ErrDenied
		}
		return relay(ctx, *connect)
	}
	if flag.NArg() != 0 || !filepath.IsAbs(*grant) || !filepath.IsAbs(*path) || !filepath.IsAbs(*script) {
		return mediation.ErrDenied
	}
	raw, e := read(*grant)
	var g mediation.Grant
	if e != nil || policy.DecodeContract(raw, &g) != nil {
		return mediation.ErrDenied
	}
	b, e := read(*script)
	if e != nil {
		return e
	}
	var a mediation.Adapter
	if len(b) > 0 && b[0] == '{' {
		if *listen == "" || connectBridge == nil {
			return mediation.ErrDenied
		}
		a, e = connectBridge(ctx, b)
	} else {
		a, e = provider.New(b)
	}
	if e != nil {
		return e
	}
	db, e := sqlite.Open(*path)
	if e != nil {
		return e
	}
	defer db.Close()
	current := func() bool {
		next, e := read(*grant)
		if e != nil || !bytes.Equal(next, raw) {
			return false
		}
		code, e := read(*script)
		return e == nil && bytes.Equal(code, b)
	}
	s, e := mediation.Open(ctx, db, g, a, current)
	if e != nil {
		return e
	}
	server := newServer(s)
	if *listen != "" {
		return broker(ctx, *listen, g.Expires, server)
	}
	return server.Run(ctx, &mcp.StdioTransport{})
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if run(ctx) != nil && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, "MCP controller unavailable")
		os.Exit(1)
	}
}

// Populated only by the optional Agent Zero build.
var connectBridge func(context.Context, []byte) (mediation.Adapter, error)
