package coordination

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
)

func TestLocalAssignments(t *testing.T) {
	if os.Getenv("ORCH_VERIFY_ISOLATION") != "1" {
		t.Skip("requires real Linux isolation")
	}
	for _, scenario := range []string{"success", "existing", "bad", "timeout", "isolation", "overflow"} {
		t.Run(scenario, func(t *testing.T) {
			root := t.TempDir()
			p := fork(t)
			limit := 5 * time.Second
			switch scenario {
			case "existing":
				if err := os.Mkdir(filepath.Join(root, "results"), 0700); err != nil {
					t.Fatal(err)
				}
			case "bad", "timeout", "isolation", "overflow":
				script := map[string]string{"bad": "printf wrong", "isolation": "test ! -e /etc/passwd && test ! -e /artifact/runner && test ! -e /artifact/other && printf OK", "timeout": "sleep 10", "overflow": "head -c 1048577 /dev/zero"}[scenario]
				if scenario == "timeout" {
					limit = 150 * time.Millisecond
				}
				tasks := []mission.Task{fixture(t, root, "a", "both", script, "OK")}
				var err error
				p, err = Compile(root, tasks, nil, 1)
				if err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), limit)
			defer cancel()
			var events []Event
			err := p.Execute(ctx, root, func(e Event) error { events = append(events, e); return nil })
			if scenario == "success" || scenario == "isolation" {
				if err != nil {
					t.Fatal(err)
				}
				data, err := os.ReadFile(filepath.Join(root, "results", "both"))
				if err != nil || string(data) != map[string]string{"success": "AB", "isolation": "OK"}[scenario] {
					t.Fatal(string(data), err)
				}
				return
			}
			if err == nil {
				t.Fatal("unexpected integration")
			}
			if scenario == "existing" && len(events) > 0 {
				t.Fatal("started despite collision")
			}
			if _, err := os.Stat(filepath.Join(root, "results", "both")); !os.IsNotExist(err) {
				t.Fatal("published partial outputs")
			}
		})
	}
}
