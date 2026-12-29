package delivery

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"github.com/Y4NN777/7codagents-orch/internal/workflow"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
	"github.com/Y4NN777/7codagents-orch/internal/store/sqlite"
)

func channelFixture(t *testing.T) (context.Context, *sqlite.DB, Config, Config, func(string, Config) string) {
	return channelWithStore(t, func(db store.Store) store.Store { return db })
}

func channelWithStore(t *testing.T, wrap func(store.Store) store.Store) (context.Context, *sqlite.DB, Config, Config, func(string, Config) string) {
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
	t.Cleanup(func() { listener.Close() })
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
	t.Cleanup(func() { db.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	done := make(chan error, 1)
	backend := wrap(db)
	go func() { done <- Serve(ctx, listener, path, backend) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return ctx, db, server, client, config
}
func TestChannel(t *testing.T) {
	ctx, db, server, client, config := channelFixture(t)
	now := time.Now()
	clientID, serverID := server.Peer, client.Peer
	var e error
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
	eventQuery, _ := json.Marshal(request{1, client.Channel, client.Contract, "S", "events"})
	if _, e := client.exchange(ctx, "POST", "/v1/control", eventQuery); e != ErrDenied {
		t.Fatal("delivery-only read", e)
	}
	server.Mode = "observe"
	config("server", server)
	if _, e := client.exchange(ctx, "POST", "/v1/control", eventQuery); e != nil {
		t.Fatal("observer events", e)
	}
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
	tr, e := supervisor.Events(ctx, config("supervisor", supervisor), "S")
	if e != nil || tr.State != "cancelled" || len(tr.Events) != 2 || tr.Events[0].State != "scheduled" {
		t.Fatal(tr, e)
	}
	if _, e = supervisor.Events(ctx, config("supervisor", client), "S"); e != ErrDenied {
		t.Fatal("revoked", e)
	}
	if _, e = supervisor.Events(ctx, config("supervisor", supervisor), "other"); e != ErrDenied {
		t.Fatal("other session", e)
	}
	worker := client
	worker.Mode = "worker"
	worker.Sessions = []string{"work"}
	server.Sessions = worker.Sessions
	config("server", server)
	if _, e = db.ScheduleRemote(ctx, "work", client.Contract, 1, 0, 1, 10, 10); e != nil {
		t.Fatal(e)
	}
	attempt := strings.Repeat("a", 32)
	act := func(action, token string, report *workflow.Report) error {
		_, err := worker.Work(ctx, config("worker", worker), action, "work", token, report)
		return err
	}
	if act("claim", attempt, nil) == nil {
		t.Fatal("supervisor issued work")
	}
	server.Mode = "worker"
	config("server", server)
	if e = act("claim", attempt, nil); e != nil {
		t.Fatal(e)
	}
	if act("claim", attempt, nil) == nil || act("renew", strings.Repeat("b", 32), nil) == nil {
		t.Fatal("duplicate or foreign worker")
	}
	if e = act("renew", attempt, nil); e != nil {
		t.Fatal(e)
	}
	report := workflow.Report{Passed: true, Digest: client.Contract, Steps: []workflow.Result{{Action: "invoke", Tool: "contains", Decision: strings.Repeat("a", 64), Input: client.Contract, Output: "private text"}}}
	if act("report", attempt, &report) == nil {
		t.Fatal("unbounded text accepted")
	}
	report.Steps[0].Output = client.Contract
	for range 2 {
		if e = act("report", attempt, &report); e != nil {
			t.Fatal(e)
		}
	}
	d, e := db.Dispatch(ctx, "work")
	if e != nil || d.State != "reported" {
		t.Fatal(d, e)
	}
	server.Mode = ""
	config("server", server)
	client.Expires = now
	if send(client, m) == nil {
		t.Fatal("expired grant")
	}
}

func TestTraceValidation(t *testing.T) {
	at := time.Now().UTC().Format(time.RFC3339Nano)
	trace := store.DispatchTrace{State: "unknown", Events: []store.DispatchEvent{{Sequence: 1, State: "leased", Updated: at, Baseline: true}}}
	if !validTrace(trace) {
		t.Fatal(trace)
	}
	trace.State = "verified"
	if validTrace(trace) {
		t.Fatal("inconsistent snapshot")
	}
	for _, ev := range []store.DispatchEvent{
		{Sequence: 2, State: "verified", Updated: at},
		{Sequence: 2, State: "verified", Updated: at, Baseline: true},
		{Sequence: 3, State: "reported", Updated: at},
		{Sequence: 2, State: "reported", Updated: "bad"},
	} {
		trace.State = ev.State
		trace.Events = append(trace.Events[:1], ev)
		if validTrace(trace) {
			t.Fatal(ev)
		}
	}
}

func TestRemoteRedirect(t *testing.T) {
	ctx, db, server, client, config := channelFixture(t)
	now := time.Now()
	m, err := mission.New("S", mission.Goal{Statement: "edit fixture", Constraints: []string{"local"}, Criteria: []mission.Criterion{{ID: "C", Statement: "verified", Mandatory: true}}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.CreateMission(ctx, m); err != nil {
		t.Fatal(err)
	}
	if _, _, err = db.Transition(ctx, "S", 1, mission.Ready, "", now); err != nil {
		t.Fatal(err)
	}
	n := store.NativeReservation{Operation: strings.Repeat("a", 32), Assignment: "edit", Model: "model", Limit: 100, Reserve: 60}
	_, a, _, err := db.BeginHostRun(ctx, "S", 2, store.HostWorkspace{Root: "/work", Digest: "before", Native: &n}, nil, "codex", now)
	if err != nil {
		t.Fatal(err)
	}
	p := store.RedirectPlan{Mission: "S", Run: a.RunID, Operation: n.Operation, Digest: "context:" + Digest([]byte("reviewed"))}
	client.Mode = "redirect"
	client.Redirect = &p
	client.Contract = RedirectContract(p)
	path := config("client", client)
	send := func() (store.Redirect, error) { return client.SendRedirect(ctx, path) }
	server.Mode = "supervise"
	server.Contract = client.Contract
	config("server", server)
	if _, err = send(); err != ErrDenied {
		t.Fatal("workflow grant", err)
	}
	server.Mode = "redirect"
	server.Redirect = &p
	config("server", server)
	changed := p
	changed.Digest = Digest([]byte("reviewed"))
	wrong := client
	wrong.Redirect = &changed
	wrong.Contract = RedirectContract(changed)
	if _, err = wrong.SendRedirect(ctx, config("wrong", wrong)); err != ErrDenied {
		t.Fatal("substituted prompt", err)
	}
	if _, err = client.Control(ctx, path, "cancel", "S"); err != ErrDenied {
		t.Fatal("cancel", err)
	}
	r, err := send()
	if err != nil || r.State != "pending" || r.ID < 1 {
		t.Fatal(r, err)
	}
	again, err := send()
	if err != nil || again != r {
		t.Fatal(again, err)
	}
	if err = db.WithdrawRedirect(ctx, "S", r.ID); err != nil {
		t.Fatal(err)
	}
	again, err = send()
	if err != nil || again.ID != r.ID || again.State != "withdrawn" {
		t.Fatal(again, err)
	}
	server.Sessions = []string{"other"}
	config("server", server)
	if _, err = send(); err != ErrDenied {
		t.Fatal("revoked", err)
	}
}

func TestInterruptedLeaseReport(t *testing.T) {
	ctx, db, server, worker, config := channelFixture(t)
	worker.Mode = "worker"
	worker.Sessions = []string{"early"}
	server.Mode, server.Sessions = worker.Mode, worker.Sessions
	if err := os.Rename(config("next", server), filepath.Join(filepath.Dir(server.Cert), "server")); err != nil {
		t.Fatal(err)
	}
	path := config("worker", worker)
	if _, err := db.ScheduleRemote(ctx, "early", worker.Contract, 1, 0, 1, 10, 7); err != nil {
		t.Fatal(err)
	}
	send := func(action string, r *workflow.Report) error {
		_, err := worker.Work(ctx, path, action, "early", strings.Repeat("b", 32), r)
		return err
	}
	if err := send("claim", nil); err != nil {
		t.Fatal(err)
	}
	r := workflow.Report{Digest: worker.Contract}
	if validReport(r) {
		t.Error("missing steps would be stored as null")
	}
	r.Steps = []workflow.Result{}
	for range 2 {
		if err := send("report", &r); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := db.DispatchReport(ctx, "early")
	expected, _ := json.Marshal(r)
	if err != nil || string(raw) != string(expected) {
		t.Fatal(err, string(raw))
	}
}

// Pause only the first write between durable storage and acknowledgement.
type delayedInbox struct {
	store.Store
	stored  chan struct{}
	release chan struct{}
}

func (d delayedInbox) Receive(ctx context.Context, channel, session string, body []byte) (bool, error) {
	fresh, err := d.Store.Receive(ctx, channel, session, body)
	if fresh && err == nil {
		close(d.stored)
		select {
		case <-d.release:
		case <-ctx.Done():
			return false, ctx.Err()
		}
	}
	return fresh, err
}

func TestDeliveryRevokedDuringAck(t *testing.T) {
	stored, release := make(chan struct{}), make(chan struct{})
	ctx, db, _, client, config := channelWithStore(t, func(db store.Store) store.Store {
		return delayedInbox{db, stored, release}
	})
	m := Message{Version: 1, Session: "S", Channel: "team", Contract: client.Contract, Workflow: Digest([]byte("workflow")), Report: Digest([]byte("report")), State: "verified"}
	path := config("sender", client)
	type response struct {
		ack string
		err error
	}
	first := make(chan response, 1)
	go func() {
		ack, err := client.Send(ctx, path, m)
		first <- response{ack, err}
	}()
	select {
	case <-stored:
	case r := <-first:
		t.Fatal("sender exited before storage", r)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	// A second, independently authorized sender replays the same result.
	raw, _ := json.Marshal(m)
	retry := config("retry", client)
	if ack, err := client.Send(ctx, retry, m); err != nil || ack != Digest(raw) {
		t.Fatal("identical replay", ack, err)
	}
	changed := m
	changed.Report = Digest([]byte("other"))
	if _, err := client.Send(ctx, retry, changed); err != ErrDenied {
		t.Fatal("conflicting replay", err)
	}
	close(release)
	if r := <-first; r.err != ErrUnknown || r.ack != "" {
		t.Fatalf("revoked sender accepted acknowledgement: %v", r)
	}
	if b, err := db.Inbox(ctx, m.Channel, m.Session); err != nil || string(b) != string(raw) {
		t.Fatal("original message lost", err)
	}
}

// Remove the client grant after the receiver reads the requested state.
// A cancellation can have committed even when the caller loses authority.
type revokeOnRead struct {
	store.Store
	path <-chan string
}

func (s revokeOnRead) Dispatch(ctx context.Context, id string) (store.Dispatch, error) {
	d, err := s.Store.Dispatch(ctx, id)
	select {
	case path := <-s.path:
		if e := os.Remove(path); e != nil {
			return store.Dispatch{}, e
		}
	default:
	}
	return d, err
}

func TestControlRevokedDuringReply(t *testing.T) {
	for _, action := range []string{"status", "cancel"} {
		t.Run(action, func(t *testing.T) {
			remove := make(chan string, 1)
			ctx, db, server, client, config := channelWithStore(t, func(db store.Store) store.Store {
				return revokeOnRead{db, remove}
			})
			server.Mode, client.Mode = "supervise", "supervise"
			if err := os.Rename(config("next", server), filepath.Join(filepath.Dir(server.Cert), "server")); err != nil {
				t.Fatal(err)
			}
			if err := db.Schedule(ctx, "S", client.Contract, 1); err != nil {
				t.Fatal(err)
			}
			path := config("operator", client)
			remove <- path
			got, err := client.Control(ctx, path, action, "S")
			wantErr, wantState := ErrDenied, "scheduled"
			if action == "cancel" {
				wantErr, wantState = ErrUnknown, "cancelled"
			}
			if err != wantErr || got.Session != "" {
				t.Errorf("revoked client received %q, %v", got.State, err)
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatal("grant was not removed", err)
			}
			current, err := client.Control(ctx, config("new-operator", client), "status", "S")
			if err != nil || current.State != wantState {
				t.Fatal(current, err)
			}
		})
	}
}
