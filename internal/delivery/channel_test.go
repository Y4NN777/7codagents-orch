package delivery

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
	"testing"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/store/sqlite"
)

func TestChannel(t *testing.T) {
	root := t.TempDir()
	save := func(name string, data []byte) string {
		path := filepath.Join(root, name)
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	now := time.Now()
	key := func() *ecdsa.PrivateKey {
		k, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if e != nil {
			t.Fatal(e)
		}
		return k
	}
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour), BasicConstraintsValid: true, IsCA: true, KeyUsage: x509.KeyUsageCertSign}
	signer := key()
	der, e := x509.CreateCertificate(rand.Reader, ca, ca, &signer.PublicKey, signer)
	if e != nil {
		t.Fatal(e)
	}
	roots := save("ca.pem", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	listener, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer listener.Close()
	issue := func(name string, serial int64, usage x509.ExtKeyUsage) (Config, string) {
		k := key()
		template := &x509.Certificate{SerialNumber: big.NewInt(serial), NotBefore: ca.NotBefore, NotAfter: ca.NotAfter, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, ExtKeyUsage: []x509.ExtKeyUsage{usage}}
		cert, e := x509.CreateCertificate(rand.Reader, template, ca, &k.PublicKey, signer)
		if e != nil {
			t.Fatal(e)
		}
		private, e := x509.MarshalECPrivateKey(k)
		if e != nil {
			t.Fatal(e)
		}
		return Config{Version: 1, Channel: "team", Sessions: []string{"S"}, Contract: Digest([]byte("contract")), CA: roots, Cert: save(name+".crt", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert})), Key: save(name+".key", pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: private})), Endpoint: "https://" + listener.Addr().String(), Expires: now.Add(time.Hour)}, Digest(cert)
	}
	server, serverID := issue("server", 2, x509.ExtKeyUsageServerAuth)
	client, clientID := issue("client", 3, x509.ExtKeyUsageClientAuth)
	server.Peer = clientID
	client.Peer = serverID
	config := func(name string, c Config) string { b, _ := json.Marshal(c); return save(name, b) }
	path := config("server", server)
	db, e := sqlite.Open(filepath.Join(root, "inbox.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, listener, path, db) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	m := Message{Version: 1, Session: "S", Channel: "team", Contract: client.Contract, Workflow: Digest([]byte("workflow")), Report: Digest([]byte("report")), State: "verified"}
	send := func(c Config, m Message) error { _, e := c.Send(ctx, config("client", c), m); return e }
	changed := client
	changed.Endpoint = "https://localhost:443"
	if _, err := client.Send(ctx, config("client", changed), m); err != ErrDenied {
		t.Fatal("changed grant", err)
	}
	bad := client
	bad.Peer = clientID
	if send(bad, m) == nil {
		t.Fatal("wrong receiver")
	}
	if _, e = db.Inbox(ctx, "team", "S"); e == nil {
		t.Fatal("sent before authenticating")
	}
	for i := 0; i < 2; i++ {
		if err := send(client, m); err != nil {
			t.Fatal(err)
		}
	}
	b, e := db.Inbox(ctx, "team", "S")
	expected, _ := json.Marshal(m)
	if e != nil || string(b) != string(expected) {
		t.Fatal("missing receipt", e)
	}
	other := m
	other.State = "unverified"
	if send(client, other) == nil {
		t.Fatal("conflicting replay")
	}
	server.Sessions = []string{"elsewhere"}
	config("server", server)
	if send(client, m) == nil {
		t.Fatal("revoked grant")
	}
	server.Sessions = []string{"S"}
	server.Peer = serverID
	config("server", server)
	if send(client, m) == nil {
		t.Fatal("wrong sender")
	}
	server.Peer = clientID
	config("server", server)
	if e = db.Schedule(ctx, "S", client.Contract, 1); e != nil {
		t.Fatal(e)
	}
	supervisor := client
	supervisor.Mode = "supervise"
	control := func(action string) (string, error) {
		d, e := supervisor.Control(ctx, config("supervisor", supervisor), action, "S")
		return d.State, e
	}
	if _, e = control("cancel"); e == nil {
		t.Fatal("delivery grant allowed cancellation")
	}
	server.Mode = "observe"
	config("server", server)
	if state, e := control("status"); e != nil || state != "scheduled" {
		t.Fatal(state, e)
	}
	if _, e = control("cancel"); e == nil {
		t.Fatal("observer allowed cancellation")
	}
	server.Mode = "supervise"
	server.Contract = Digest([]byte("other"))
	config("server", server)
	if _, e = control("cancel"); e == nil {
		t.Fatal("wrong contract")
	}
	server.Contract = client.Contract
	config("server", server)
	if send(client, m) == nil {
		t.Fatal("control channel accepted result writes")
	}
	for i := 0; i < 2; i++ {
		if state, e := control("cancel"); e != nil || state != "cancelled" {
			t.Fatal(state, e)
		}
	}
	if _, e = control("launch"); e == nil {
		t.Fatal("unexpected operation")
	}
	server.Mode = ""
	config("server", server)
	client.Expires = now
	if send(client, m) == nil {
		t.Fatal("expired grant")
	}
}
