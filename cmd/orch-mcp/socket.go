package main

import (
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/mediation"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// broker accepts one client in a dedicated, owner-only directory. Mount
// only this directory read-only into the assigned native environment.
func broker(ctx context.Context, path string, until time.Time, s *mcp.Server) error {
	dir := filepath.Dir(path)
	real, e := filepath.EvalSymlinks(dir)
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || e != nil || real != dir {
		return mediation.ErrDenied
	}
	info, e := os.Stat(dir)
	if e != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		return mediation.ErrDenied
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(st.Uid) != os.Geteuid() {
		return mediation.ErrDenied
	}
	ln, e := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if e != nil {
		return e
	}
	defer ln.Close()
	stop := context.AfterFunc(ctx, func() { ln.Close() })
	defer stop()
	if e = ln.SetDeadline(until); e != nil {
		return e
	}
	conn, e := ln.AcceptUnix()
	if e != nil {
		return e
	}
	defer conn.Close()
	ln.Close()
	if e = conn.SetDeadline(until); e != nil {
		return e
	}
	// Bound cumulative input even when a client never terminates a frame.
	reader := struct {
		io.Reader
		io.Closer
	}{io.LimitReader(conn, 16<<20), conn}
	return s.Run(ctx, &mcp.IOTransport{Reader: reader, Writer: conn})
}

// relay has no database, grant, provider or credential settings.
func relay(ctx context.Context, path string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return mediation.ErrDenied
	}
	c, e := net.DialUnix("unix", nil, &net.UnixAddr{Name: path, Net: "unix"})
	if e != nil {
		return e
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	go func() { io.Copy(c, os.Stdin); c.CloseWrite() }()
	_, e = io.Copy(os.Stdout, c)
	return e
}
