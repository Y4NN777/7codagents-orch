// Package agentzero implements the optional native browser provider.
// Only the trusted controller receives the grant-bound Unix socket.
package agentzero

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"os"
	"path/filepath"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/mediation"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/provider"
	bridge "github.com/Y4NN777/7orchbridge/sdk/go"
)

type Adapter struct {
	client  *bridge.Client
	session bridge.Session
}

// Connect observes an existing session. Never create one during recovery.
func Connect(ctx context.Context, socket, instance, generation string) (Adapter, error) {
	c, e := bridge.New(socket)
	if e != nil {
		return Adapter{}, provider.ErrUnavailable
	}
	s, e := c.Observe(ctx)
	if e != nil || s.Instance != instance || s.Generation != generation {
		return Adapter{}, provider.ErrUnavailable
	}
	return Adapter{c, s}, nil
}
func (a Adapter) Fingerprint() string {
	return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte("7orchbridge/browser.capture/v1/"+a.session.Instance+"/"+a.session.Generation)))
}
func (a Adapter) Bound(g mediation.Grant) bool {
	s := a.session
	return s.Bound && s.Version == 1 && s.Agent == g.Host && s.Assignment == g.Assignment && s.Mission == g.Mission && s.Revision == g.Revision && s.Grant == g.ID && !g.Expires.After(time.Unix(s.Expires, 0))
}

// Call performs a second pixel check on the controller before publishing.
// The provider returns only an artifact digest to the worker-facing service.
func (a Adapter) Call(ctx context.Context, root, id, tool, input string) (string, error) {
	deadline, ok := ctx.Deadline()
	if !ok || a.client == nil || !mission.ValidID(id) || tool != "browser.capture" || len(input) > 100 || !filepath.IsAbs(root) {
		return "", provider.ErrUnavailable
	}
	var req struct {
		Label string `json:"label"`
	}
	if json.Unmarshal([]byte(input), &req) != nil {
		return "", provider.ErrResult
	}
	canonical, _ := json.Marshal(req)
	if string(canonical) != input {
		return "", provider.ErrResult
	}
	shot, e := a.client.Capture(ctx, a.session, id, req.Label, deadline)
	if e != nil || shot.State != "completed" || shot.Revision != a.session.Revision || shot.Digest != fmt.Sprintf("sha256:%x", sha256.Sum256(shot.Data)) {
		return "", provider.ErrResult
	}
	img, e := jpeg.Decode(bytes.NewReader(shot.Data))
	if e != nil {
		return "", provider.ErrResult
	}
	marker := sha256.Sum256([]byte(req.Label))
	for bit := 0; bit < 32; bit++ {
		r, g, b, _ := img.At(16*bit+6, 12).RGBA()
		if ((r + g + b) > 3*32768) != (marker[bit/8]&(128>>(bit%8)) != 0) {
			return "", provider.ErrResult
		}
	}
	dir := filepath.Join(root, id)
	if ctx.Err() != nil || os.Mkdir(dir, 0700) != nil {
		return "", provider.ErrResult
	}
	f, e := os.OpenFile(filepath.Join(dir, "capture.jpg"), os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if e != nil {
		return "", provider.ErrResult
	}
	if _, e = f.Write(shot.Data); e == nil {
		e = f.Sync()
	}
	if closeErr := f.Close(); e != nil || closeErr != nil {
		return "", provider.ErrResult
	}
	return shot.Digest, nil
}
