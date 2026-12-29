package policy

import (
	"testing"
	"time"
)

const example = `{"version":1,"max_attempts":2,"timeout_seconds":30,"workspace_root":"/tmp/project","rules":[{"actor":"operator","action":"launch","resource":"local","effect":"approve"},{"actor":"operator","action":"verify","resource":"local","effect":"allow"},{"actor":"controller","action":"invoke","resource":"file.digest","effect":"allow"},{"actor":"controller","action":"invoke","resource":"file.digest","effect":"deny"}]}`

func TestPolicy(t *testing.T) {
	p, err := Parse([]byte(example))
	if err != nil {
		t.Fatal(err)
	}
	r := Request{Actor: Operator, Action: Launch, Resource: "local", Mission: "M", Revision: 2, Workspace: "/tmp/project/ws", Timeout: time.Second, Input: "sha256:input", Attempt: 1, Subject: "work"}
	pending := p.Decide(r)
	if pending.Effect != Approve || pending.Digest == "" {
		t.Fatal(pending)
	}
	r.Authorization = pending.Digest
	if d := p.Decide(r); d.Effect != Allow {
		t.Fatal(d)
	}
	for name, mutate := range map[string]func(*Request){
		"revision": func(q *Request) { q.Revision++ }, "command": func(q *Request) { q.Subject = "other" }, "mission": func(q *Request) { q.Mission = "other" }, "input": func(q *Request) { q.Input = "other" }, "scope": func(q *Request) { q.Workspace = "/tmp/project/ws2" }, "actor": func(q *Request) { q.Actor = Worker }, "deadline": func(q *Request) { q.Timeout = time.Minute }, "unbounded": func(q *Request) { q.Timeout = 0 }, "attempts": func(q *Request) { q.Attempt = 3 }, "sibling": func(q *Request) { q.Workspace = "/tmp/project2/ws" }, "unknown": func(q *Request) { q.Resource = "unknown" }, "denied": func(q *Request) { q.Actor = Controller; q.Action = Invoke; q.Resource = "file.digest" },
	} {
		q := r
		mutate(&q)
		if p.Decide(q).Effect == Allow {
			t.Fatal(name)
		}
	}
	p.RequireIsolation = true
	r.Authorization = ""
	if p.Decide(r).Effect != Deny {
		t.Fatal("missing enforcement")
	}
	r.Isolated = true
	if p.Decide(r).Effect != Approve {
		t.Fatal("missing approval gate")
	}
	p.NoNetwork = true
	if p.Decide(r).Effect != Deny {
		t.Fatal("write confinement cannot establish offline operation")
	}
}
func TestStrictProfile(t *testing.T) {
	for _, bad := range []string{"{}", example + "{}", `{"version":1,"version":1}`, example[:len(example)-1] + `,"unknown":true}`, example[:len(example)-1] + `,"max_attempts":3}`} {
		if _, err := Parse([]byte(bad)); err == nil {
			t.Fatal(bad)
		}
	}
}
