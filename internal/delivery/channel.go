// Package delivery transfers digest-only workflow outcomes between controllers.
package delivery

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/policy"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

type Config struct {
	Redirect *store.RedirectPlan `json:"redirect,omitempty"`
	Mode     string              `json:"mode,omitempty"`
	Version  int                 `json:"version"`
	Channel  string              `json:"channel"`
	Sessions []string            `json:"sessions"`
	Contract string              `json:"contract_digest"`
	CA       string              `json:"ca"`
	Cert     string              `json:"certificate"`
	Key      string              `json:"private_key"`
	Endpoint string              `json:"endpoint"`
	Peer     string              `json:"peer_digest"`
	Expires  time.Time           `json:"expires"`
}
type Message struct {
	Version  int    `json:"version"`
	Channel  string `json:"channel"`
	Session  string `json:"session"`
	Contract string `json:"contract_digest"`
	Workflow string `json:"workflow_digest"`
	Report   string `json:"report_digest"`
	State    string `json:"state"`
}

var ErrDenied = errors.New("delivery refused")
var ErrUnknown = errors.New("delivery unconfirmed")
var hash = regexp.MustCompile("^sha256:[a-f0-9]{64}$")

func Digest(b []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(b)) }
func Load(path string) (Config, error) {
	var c Config
	f, e := os.Open(path)
	if e != nil {
		return c, ErrDenied
	}
	defer f.Close()
	raw, e := io.ReadAll(io.LimitReader(f, 65537))
	if e != nil || len(raw) > 65536 || policy.DecodeContract(raw, &c) != nil || c.Version != 1 || !mission.ValidID(c.Channel) || !hash.MatchString(c.Contract) || !hash.MatchString(c.Peer) || !time.Now().Before(c.Expires) || len(c.Sessions) == 0 || len(c.Sessions) > 1000 {
		return Config{}, ErrDenied
	}
	if c.Mode == "redirect" {
		if !c.validRedirect() {
			return Config{}, ErrDenied
		}
	} else if c.Redirect != nil || c.Mode != "" && c.Mode != "deliver" && c.Mode != "observe" && c.Mode != "supervise" && c.Mode != "worker" {
		return Config{}, ErrDenied
	}
	for _, id := range c.Sessions {
		if !mission.ValidID(id) {
			return Config{}, ErrDenied
		}
	}
	u, e := url.Parse(c.Endpoint)
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || c.Endpoint != "https://"+u.Host || !filepath.IsAbs(c.CA) || !filepath.IsAbs(c.Cert) || !filepath.IsAbs(c.Key) {
		return Config{}, ErrDenied
	}
	return c, nil
}
func (c Config) permits(m Message) bool {
	return (c.Mode == "" || c.Mode == "deliver") && m.Version == 1 && m.Channel == c.Channel && m.Contract == c.Contract && slices.Contains(c.Sessions, m.Session) && hash.MatchString(m.Workflow) && hash.MatchString(m.Report) && (m.State == "verified" || m.State == "unverified") && time.Now().Before(c.Expires)
}
func (c Config) transport(server bool) (*tls.Config, error) {
	info, e := os.Lstat(c.Key)
	if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, ErrDenied
	}
	pair, e := tls.LoadX509KeyPair(c.Cert, c.Key)
	if e != nil {
		return nil, ErrDenied
	}
	roots := x509.NewCertPool()
	pem, e := os.ReadFile(c.CA)
	if e != nil || !roots.AppendCertsFromPEM(pem) {
		return nil, ErrDenied
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{pair}}
	if server {
		cfg.ClientCAs = roots
		cfg.ClientAuth = tls.RequireAndVerifyClientCert
	} else {
		cfg.RootCAs = roots
		cfg.VerifyConnection = func(s tls.ConnectionState) error {
			if len(s.VerifiedChains) == 0 || Digest(s.PeerCertificates[0].Raw) != c.Peer || !time.Now().Before(c.Expires) {
				return ErrDenied
			}
			return nil
		}
	}
	return cfg, nil
}

const route = "/v1/results"

// Current compares the complete grant with the one reviewed at startup.
func (c Config) Current(path string) bool {
	next, e := Load(path)
	if e != nil {
		return false
	}
	a, _ := json.Marshal(c)
	b, _ := json.Marshal(next)
	return bytes.Equal(a, b)
}

func (c Config) Send(ctx context.Context, path string, m Message) (string, error) {
	if !c.Current(path) || !c.permits(m) {
		return "", ErrDenied
	}
	b, _ := json.Marshal(m)
	ack, e := c.exchange(ctx, http.MethodPut, route, b)
	if e != nil {
		return "", e
	}
	// Storage may already have succeeded even if authorization expired.
	if ack != Digest(b) || !c.Current(path) {
		return "", ErrUnknown
	}
	return ack, nil
}

func (c Config) exchange(ctx context.Context, method, endpoint string, b []byte) (string, error) {
	cfg, e := c.transport(false)
	if e != nil {
		return "", e
	}
	tr := &http.Transport{TLSClientConfig: cfg, DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 8192}
	client := http.Client{Transport: tr, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	req, e := http.NewRequestWithContext(ctx, method, c.Endpoint+endpoint, bytes.NewReader(b))
	if e != nil {
		return "", ErrDenied
	}
	req.Header.Set("Content-Type", "application/json")
	res, e := client.Do(req)
	if e != nil {
		return "", ErrUnknown
	}
	defer res.Body.Close()
	if res.StatusCode == 403 || res.StatusCode == 409 {
		return "", ErrDenied
	}
	ack, e := io.ReadAll(io.LimitReader(res.Body, 4097))
	if e != nil || res.StatusCode != 200 || len(ack) > 4096 {
		return "", ErrUnknown
	}
	return string(ack), nil
}

func Serve(ctx context.Context, ln net.Listener, path string, db store.Store) error {
	initial, e := Load(path)
	if e != nil {
		return e
	}
	cfg, e := initial.transport(true)
	if e != nil {
		return e
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || len(r.TLS.VerifiedChains) == 0 || r.Header.Get("Content-Type") != "application/json" {
			w.WriteHeader(403)
			return
		}
		limit := int64(4096)
		work := r.Method == http.MethodPost && r.RequestURI == "/v1/work"
		if work {
			limit = 65536
		}
		b, e := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
		if e != nil {
			w.WriteHeader(400)
			return
		}
		c, e := Load(path)
		if e != nil || c.CA != initial.CA || c.Cert != initial.Cert || c.Key != initial.Key || c.Endpoint != initial.Endpoint || c.Peer != Digest(r.TLS.PeerCertificates[0].Raw) {
			w.WriteHeader(403)
			return
		}
		if work {
			c.handleWork(w, r, db, b)
			return
		}
		if r.Method == http.MethodPost && r.RequestURI == redirectRoute {
			c.handleRedirect(w, r, db, b)
			return
		}
		if r.Method == http.MethodPost && r.RequestURI == "/v1/control" {
			c.handleControl(w, r, db, b)
			return
		}
		var m Message
		if r.Method != http.MethodPut || r.RequestURI != route || policy.DecodeContract(b, &m) != nil || !c.permits(m) {
			w.WriteHeader(403)
			return
		}
		body, _ := json.Marshal(m)
		if _, e = db.Receive(r.Context(), m.Channel, m.Session, body); e != nil {
			if errors.Is(e, store.ErrStaleRevision) {
				w.WriteHeader(409)
			} else {
				w.WriteHeader(503)
			}
			return
		}
		io.WriteString(w, Digest(body))
	})
	srv := &http.Server{Handler: handler, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, MaxHeaderBytes: 8192, ErrorLog: log.New(io.Discard, "", 0)}
	srv.SetKeepAlivesEnabled(false)
	stop := context.AfterFunc(ctx, func() { srv.Close() })
	defer stop()
	e = srv.Serve(tls.NewListener(ln, cfg))
	if errors.Is(e, http.ErrServerClosed) && ctx.Err() != nil {
		return nil
	}
	return e
}
