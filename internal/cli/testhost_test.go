package cli

import (
	"fmt"
	"io"

	"github.com/Y4NN777/7codagents-orch/internal/host"
)

// testClaudeHost is a deterministic stand-in for the Claude adapter so CLI
// tests never execute the real claude binary.
type testClaudeHost struct{}

func (testClaudeHost) Probe() host.Capabilities {
	return host.Capabilities{
		Host:        "claude-code",
		Version:     "test-stub",
		Launch:      host.Advisory,
		Resume:      host.Advisory,
		Stop:        host.Enforced,
		EventStream: host.Advisory,
	}
}

func (testClaudeHost) Start(spec host.LaunchSpec) (host.RunHandle, <-chan host.Event, error) {
	return host.RunHandle{}, nil, fmt.Errorf("%w: test adapter", host.ErrUnsupported)
}

func (testClaudeHost) Resume(spec host.ResumeSpec) (host.RunHandle, <-chan host.Event, error) {
	return host.RunHandle{}, nil, fmt.Errorf("%w: test adapter", host.ErrUnsupported)
}

func (testClaudeHost) Stop(handle host.RunHandle) error {
	return fmt.Errorf("%w: test adapter", host.ErrUnknownRun)
}

// testCodexHost is a deterministic stand-in for the Codex adapter so CLI tests
// never execute the real codex binary.
type testCodexHost struct{}

func (testCodexHost) Probe() host.Capabilities {
	return host.Capabilities{
		Host:        "codex",
		Version:     "codex-stub",
		Launch:      host.Advisory,
		Resume:      host.Advisory,
		Stop:        host.Enforced,
		EventStream: host.Advisory,
	}
}

func (testCodexHost) Start(spec host.LaunchSpec) (host.RunHandle, <-chan host.Event, error) {
	return host.RunHandle{}, nil, fmt.Errorf("%w: test adapter", host.ErrUnsupported)
}

func (testCodexHost) Resume(spec host.ResumeSpec) (host.RunHandle, <-chan host.Event, error) {
	return host.RunHandle{}, nil, fmt.Errorf("%w: test adapter", host.ErrUnsupported)
}

func (testCodexHost) Stop(handle host.RunHandle) error {
	return fmt.Errorf("%w: test adapter", host.ErrUnknownRun)
}

func newTestApp(stdout, stderr io.Writer) *App {
	app := New(stdout, stderr)
	app.Claude = testClaudeHost{}
	app.Codex = testCodexHost{}
	return app
}
