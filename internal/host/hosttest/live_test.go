//go:build live

package hosttest

import (
	"crypto/sha256"
	"fmt"
	"testing"

	"github.com/Y4NN777/7codagents-orch/internal/host"
)

func TestReplyEvidence(t *testing.T) {
	started := host.Event{Type: "session.started", Payload: map[string]any{"session_id": "native"}}
	output := host.Event{Type: host.EventRunOutput, Payload: map[string]any{"stream": "assistant", "text_sha256": fmt.Sprintf("%x", sha256.Sum256([]byte("OK")))}}
	valid := []host.Event{started, output}
	if err := checkReply(valid, "native", "OK"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		events    []host.Event
		id, reply string
	}{
		{valid, "wrong", "OK"}, {valid, "native", "wrong"}, {valid[:1], "native", "OK"}, {valid[1:], "native", "OK"},
		{append(valid, host.Event{Type: "run.tool_use"}), "native", "OK"},
		{append(valid, output), "native", "OK"},
	} {
		if checkReply(tc.events, tc.id, tc.reply) == nil {
			t.Fatal("accepted inconsistent live evidence")
		}
	}
}
