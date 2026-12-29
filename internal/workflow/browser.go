package workflow

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

var ErrBrowser = errors.New("isolated Chrome unavailable or DOM capture failed")

type capture struct {
	data   bytes.Buffer
	cancel context.CancelFunc
}

func (c *capture) Write(p []byte) (int, error) {
	if len(p) > limit-c.data.Len() {
		c.cancel()
		return 0, ErrBrowser
	}
	return c.data.Write(p)
}

// Render a single disposable page. Neither a caller URL nor a caller profile
// is accepted. Keep the browser sandbox enabled inside the network namespace.
func render(parent context.Context, dir, html string) (string, error) {
	page, err := os.MkdirTemp(dir, "page-")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(page, "index.html"), []byte(html), 0600); err != nil {
		return "", err
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	out := &capture{cancel: cancel}
	cmd := exec.CommandContext(ctx, "/usr/bin/bwrap", "--unshare-all", "--die-with-parent", "--new-session", "--cap-drop", "ALL",
		"--ro-bind", "/usr", "/usr", "--symlink", "usr/bin", "/bin", "--symlink", "usr/lib", "/lib", "--symlink", "usr/lib64", "/lib64",
		"--ro-bind", "/opt/google/chrome", "/browser", "--ro-bind", page, "/artifact", "--proc", "/proc", "--dev", "/dev", "--size", "268435456", "--tmpfs", "/tmp",
		"--clearenv", "--setenv", "PATH", "/usr/bin:/bin", "--setenv", "HOME", "/tmp", "--", "/browser/chrome", "--headless", "--no-first-run",
		"--user-data-dir=/tmp/profile", "--disable-background-networking", "--disable-gpu", "--disable-dev-shm-usage", "--dump-dom", "file:///artifact/index.html")
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	cmd.Dir = page
	cmd.Stdout = out
	cmd.WaitDelay = time.Second
	err = cmd.Run()
	if parent.Err() != nil {
		return "", parent.Err()
	}
	if err != nil || ctx.Err() != nil || out.data.Len() == 0 {
		return "", ErrBrowser
	}
	return out.data.String(), nil
}
