package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/Y4NN777/7codagents-orch/internal/store/sqlite"
)

func TestWorkflowEvents(t *testing.T) {
	db := dbPath(t)
	st, err := sqlite.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err = st.Schedule(ctx, "job", "contract", 1); err != nil {
		t.Fatal(err)
	}
	if err = st.Reserve(ctx, "job", "contract"); err != nil {
		t.Fatal(err)
	}
	if err = st.PublishDispatch(ctx, "job", "contract", true, []byte(`{"private":"hidden"}`)); err != nil {
		t.Fatal(err)
	}
	st.Close()
	args := []string{"workflow", "events", "--session", "job"}
	code, env := runDB(t, db, args...)
	if code != 0 {
		t.Fatal(code, env.Error)
	}
	r := resultMap(t, env)
	if r["cursor"] != float64(3) || len(r["events"].([]any)) != 3 {
		t.Fatal(r)
	}
	for _, bad := range [][]string{{"--after", "-1"}, {"--after", "4"}, {"--remote", ""}} {
		if code, _ := runDB(t, db, append(args, bad...)...); code == 0 {
			t.Fatal(bad)
		}
	}
	var out, progress bytes.Buffer
	app := newTestApp(&out, &progress)
	app.DBPath = db
	if code := app.Run([]string{"--json", "workflow", "events", "--session", "job", "--after", "1", "--follow"}); code != 0 {
		t.Fatal(out.String())
	}
	if json.Unmarshal(out.Bytes(), &env) != nil || bytes.Contains(out.Bytes(), []byte("hidden")) || bytes.Contains(progress.Bytes(), []byte("hidden")) {
		t.Fatal(out.String(), progress.String())
	}
	lines := bytes.Split(bytes.TrimSpace(progress.Bytes()), []byte("\n"))
	if len(lines) != 2 || !bytes.Contains(lines[0], []byte(`"state":"reserved"`)) || !bytes.Contains(lines[1], []byte(`"state":"verified"`)) {
		t.Fatal(progress.String())
	}
	code, env = runDB(t, db, append(args, "--after", "3")...)
	if code != 0 || len(resultMap(t, env)["events"].([]any)) != 0 {
		t.Fatal(code, env)
	}

	for _, follow := range []bool{false, true} {
		out.Reset()
		progress.Reset()
		human := append([]string{}, args...)
		if follow {
			human = append(human, "--follow")
		}
		if code := app.Run(human); code != 0 {
			t.Fatal(code)
		}
		if !bytes.Contains(out.Bytes(), []byte("job  verified  cursor 3")) || bytes.Contains(out.Bytes(), []byte("map[")) {
			t.Fatal(out.String())
		}
		events := out.String()
		if follow {
			events = progress.String()
		}
		if !bytes.Contains([]byte(events), []byte("job  #2  reserved")) || bytes.Contains([]byte(events), []byte("{")) {
			t.Fatal(events)
		}
	}
}
