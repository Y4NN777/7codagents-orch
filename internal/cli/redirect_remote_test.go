package cli

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/delivery"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"github.com/Y4NN777/7codagents-orch/internal/store/sqlite"
)

// Pin two disposable, independently trusted loopback certificates.
func redirectChannel(t *testing.T, db string, preview map[string]any) string {
	t.Helper()
	dir := t.TempDir()
	save := func(name string, b []byte) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	makePeer := func(role string) (delivery.Config, string) {
		var c delivery.Config
		raw, _ := json.Marshal(preview)
		if err := json.Unmarshal(raw, &c); err != nil {
			t.Fatal(err)
		}
		c.Version = 1
		c.Channel = "test"
		c.Endpoint = "https://" + ln.Addr().String()
		c.Expires = time.Now().Add(time.Minute)
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		template := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Minute), NotAfter: c.Expires, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, KeyUsage: x509.KeyUsageDigitalSignature}
		der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
		if err != nil {
			t.Fatal(err)
		}
		private, err := x509.MarshalECPrivateKey(key)
		if err != nil {
			t.Fatal(err)
		}
		c.Cert = save(role+".pem", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
		c.Key = save(role+".key", pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: private}))
		return c, delivery.Digest(der)
	}
	client, cp := makePeer("client")
	server, sp := makePeer("server")
	server.CA, server.Peer = client.Cert, cp
	client.CA, client.Peer = server.Cert, sp
	s, _ := json.Marshal(server)
	path := save("server.json", s)
	st, err := sqlite.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- delivery.Serve(ctx, ln, path, &loseRedirectReceipt{Store: st}) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
		st.Close()
	})
	b, _ := json.Marshal(client)
	return save("client.json", b)
}

// Simulate an unconfirmed outcome after the receiver committed the row.
type loseRedirectReceipt struct {
	store.Store
	lost atomic.Bool
}

func (s *loseRedirectReceipt) ApplyRedirect(ctx context.Context, p store.RedirectPlan) (store.Redirect, error) {
	r, err := s.Store.ApplyRedirect(ctx, p)
	if err == nil && !s.lost.Swap(true) {
		return store.Redirect{}, context.Canceled
	}
	return r, err
}
