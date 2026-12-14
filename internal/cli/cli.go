// Package cli implements the machine/human interface. It owns input parsing
// and output only; mission transitions, policy and storage belong to services.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Y4NN777/7codagents-orch/internal/host"
	"github.com/Y4NN777/7codagents-orch/internal/host/fake"
)

// Version is the CLI contract version, not a product release.
const Version = "0.1.0-dev"

// Exit codes are part of the external contract (docs/04, §17.5).
const (
	ExitOK           = 0
	ExitFailed       = 1
	ExitUsage        = 2
	ExitBlocked      = 3
	ExitUnsupported  = 4
	ExitInconsistent = 5
)

// Envelope is the stable JSON shape for every command.
type Envelope struct {
	SchemaVersion string    `json:"schema_version"`
	OK            bool      `json:"ok"`
	Result        any       `json:"result,omitempty"`
	Error         *APIError `json:"error,omitempty"`
}

// APIError is a machine-readable failure.
type APIError struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
}

// codedError carries an exit code and error kind through dispatch.
type codedError struct {
	code int
	kind string
	err  error
}

func (e *codedError) Error() string { return e.err.Error() }
func (e *codedError) Unwrap() error { return e.err }

func usagef(format string, args ...any) error {
	return &codedError{code: ExitUsage, kind: "usage", err: fmt.Errorf(format, args...)}
}

func failf(kind string, err error) error {
	return &codedError{code: ExitFailed, kind: kind, err: err}
}

// App is the CLI composition root.
type App struct {
	Ctx    context.Context
	Stdout io.Writer
	Stderr io.Writer
	Fake   host.Host
	// Root is the repository root used by doctor; empty means discover.
	Root string
	// DBPath overrides the state database; empty uses ORCH_DB or
	// .orch/state.db in the working directory.
	DBPath string
}

// New returns an App wired with the fake host.
func New(stdout, stderr io.Writer) *App {
	return &App{Stdout: stdout, Stderr: stderr, Fake: fake.New(nil), Ctx: context.Background()}
}

// Run parses args (without the program name) and returns a process exit code.
func (a *App) Run(args []string) int {
	jsonOut := false
	for len(args) > 0 {
		switch {
		case args[0] == "--json":
			jsonOut = true
			args = args[1:]
		case args[0] == "--db":
			if len(args) < 2 {
				return a.finish(jsonOut, nil, usagef("--db requires a path"))
			}
			a.DBPath = args[1]
			args = args[2:]
		case strings.HasPrefix(args[0], "--db="):
			a.DBPath = strings.TrimPrefix(args[0], "--db=")
			args = args[1:]
		default:
			goto parsed
		}
	}
parsed:

	result, err := a.dispatch(args)
	return a.finish(jsonOut, result, err)
}

// finish renders the result and maps the error to an exit code.
func (a *App) finish(jsonOut bool, result any, err error) int {
	code := ExitOK
	if err != nil {
		code = ExitFailed
		var coded *codedError
		if errors.As(err, &coded) {
			code = coded.code
		}
	}

	if jsonOut {
		env := Envelope{SchemaVersion: "1", OK: err == nil, Result: result}
		if err != nil {
			kind := "internal"
			var coded *codedError
			if errors.As(err, &coded) {
				kind = coded.kind
			}
			env.Error = &APIError{Kind: kind, Message: err.Error()}
		}
		enc := json.NewEncoder(a.Stdout)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		if encodeErr := enc.Encode(env); encodeErr != nil {
			fmt.Fprintf(a.Stderr, "orch: encode output: %v\n", encodeErr)
			return ExitFailed
		}
	} else if err != nil {
		fmt.Fprintf(a.Stderr, "orch: %v\n", err)
	} else if text, ok := result.(string); ok && text != "" {
		fmt.Fprintln(a.Stdout, text)
	}

	return code
}

func (a *App) dispatch(args []string) (any, error) {
	if len(args) == 0 {
		return nil, usagef("no command; try: orch version | doctor | host list | host simulate")
	}
	switch args[0] {
	case "version":
		return a.version()
	case "doctor":
		return a.doctor()
	case "host":
		return a.host(args[1:])
	case "mission":
		return a.missionCmd(args[1:])
	default:
		return nil, usagef("unknown command %q", args[0])
	}
}

func (a *App) version() (any, error) {
	return map[string]any{
		"version":        Version,
		"go":             runtime.Version(),
		"schema_version": "1",
	}, nil
}

type check struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

func (a *App) doctor() (any, error) {
	root := a.Root
	if root == "" {
		var err error
		root, err = findRoot()
		if err != nil {
			return nil, failf("layout", err)
		}
	}

	checks := []check{
		{Name: "go", OK: true, Detail: runtime.Version()},
		{Name: "git", Detail: toolVersion("git")},
	}
	checks[1].OK = checks[1].Detail != "not found"

	schemas := []string{"mission.schema.json", "event.schema.json", "verification-receipt.schema.json"}
	for _, name := range schemas {
		path := filepath.Join(root, "schemas", name)
		detail, err := parseJSONFile(path)
		if err != nil {
			checks = append(checks, check{Name: "schema:" + name, Detail: err.Error()})
			continue
		}
		checks = append(checks, check{Name: "schema:" + name, OK: true, Detail: detail})
	}

	allOK := true
	for _, c := range checks {
		if !c.OK {
			allOK = false
		}
	}
	result := map[string]any{"checks": checks, "ok": allOK}
	if !allOK {
		return result, failf("doctor", errors.New("one or more checks failed"))
	}
	return result, nil
}

func (a *App) host(args []string) (any, error) {
	if len(args) == 0 {
		return nil, usagef("host requires a subcommand: list | probe | simulate")
	}
	switch args[0] {
	case "list":
		return []host.Capabilities{a.Fake.Probe()}, nil
	case "probe":
		return a.Fake.Probe(), nil
	case "simulate":
		return a.simulate(args[1:])
	default:
		return nil, usagef("unknown host subcommand %q", args[0])
	}
}

func (a *App) simulate(args []string) (any, error) {
	scenario, mission, assignment, workspace := fake.ScenarioSuccess, "", "", ""
	argv := []string{"fake-agent", "--noop"}
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--scenario":
			if i+1 >= len(args) {
				return nil, usagef("--scenario requires a value")
			}
			scenario = args[i+1]
			i++
		case "--mission":
			if i+1 >= len(args) {
				return nil, usagef("--mission requires a value")
			}
			mission = args[i+1]
			i++
		case "--assignment":
			if i+1 >= len(args) {
				return nil, usagef("--assignment requires a value")
			}
			assignment = args[i+1]
			i++
		case "--workspace":
			if i+1 >= len(args) {
				return nil, usagef("--workspace requires a value")
			}
			workspace = args[i+1]
			i++
		default:
			argv = append(argv[:0], args[i:]...)
			i = len(args)
		}
	}

	handle, events, err := a.Fake.Start(host.LaunchSpec{
		AssignmentID: assignment,
		MissionID:    mission,
		Workspace:    workspace,
		Argv:         argv,
		Scenario:     scenario,
	})
	if err != nil {
		if errors.Is(err, host.ErrUnsupported) {
			return nil, &codedError{code: ExitUnsupported, kind: "unsupported", err: err}
		}
		return nil, &codedError{code: ExitUsage, kind: "invalid_input", err: err}
	}
	if err := a.Fake.Stop(handle); err != nil {
		return nil, failf("host", err)
	}

	return map[string]any{
		"run":      handle,
		"events":   events,
		"outcome":  outcome(events),
		"scenario": scenario,
		"adapter":  "fake",
	}, nil
}

func outcome(events []host.Event) map[string]any {
	if len(events) == 0 {
		return map[string]any{"status": "unknown"}
	}
	last := events[len(events)-1]
	switch last.Type {
	case "run.terminated":
		status := "exited"
		if crash, _ := last.Payload["crash"].(bool); crash {
			status = "crashed"
		}
		if timeout, _ := last.Payload["timeout"].(bool); timeout {
			status = "timeout"
		}
		return map[string]any{
			"status":    status,
			"exit_code": last.Payload["exit_code"],
		}
	default:
		return map[string]any{"status": "running"}
	}
}

func findRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("go.mod not found in this directory or its parents")
		}
		dir = parent
	}
}

func parseJSONFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	info, _ := os.Stat(path)
	return fmt.Sprintf("%s (%d bytes)", path, info.Size()), nil
}

func toolVersion(name string) string {
	path, err := exec.LookPath(name)
	if err != nil {
		return "not found"
	}
	out, err := exec.Command(path, "--version").Output()
	if err != nil {
		return path
	}
	return strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
}
