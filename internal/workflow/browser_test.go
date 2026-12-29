package workflow

import (
	"context"
	"errors"
	"os"
	"testing"
)

func TestBrowserRegression(t *testing.T) {
	if os.Getenv("ORCH_VERIFY_BROWSER") != "1" {
		t.Skip("requires local Chrome and Bubblewrap")
	}
	p := profile(t, "browser-dom", "contains")
	spec := Spec{Version: 1, ID: "QA", Input: `<button disabled>Save</button><script>document.querySelector("button").disabled=true</script>`, Steps: []Step{{Tool: "browser-dom"}, {Tool: "contains", Match: "<button>Save</button>"}}}
	if r, err := Run(context.Background(), p, spec); !errors.Is(err, ErrCheck) || r.Passed {
		t.Fatal(r, err)
	}
	spec.Input = `<button disabled>Save</button><script>document.querySelector("button").disabled=false</script>`
	if r, err := Run(context.Background(), p, spec); err != nil || !r.Passed {
		t.Fatal(r, err)
	}
}
