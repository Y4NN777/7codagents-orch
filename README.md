# 7codagents-orch

**An orchestration layer for software engineering agents, aiming to be deterministic and programmable.**

7codagents-orch aims to make coding agents more capable, reliable and easier to work with throughout the software development process.

The intended direction is to build on existing coding agents such as Claude Code and Codex, adding ways to collaborate, use tools, manage context and verify results around them.

Written in Go and Bash. Designed to be local-first, self-hostable and extensible.

## Why 7codagents-orch?

Building software involves much more than writing code. It requires understanding problems, making decisions, designing systems, testing, reviewing, delivering and maintaining them.

Coding agents can help with these activities, but managing their instructions, context, tools and interactions often requires considerable manual effort.

The long-term goal is to simplify this without taking control away from the engineer or replacing existing coding agents.

## What it brings

The intended capability set, beyond what is currently implemented:

- **Software engineering:** skills and workflows for research, design, development, testing, review and delivery.
- **Agent orchestration:** assign tasks, coordinate agents, manage dependencies and run work in parallel when needed.
- **Skills:** discover, create, share, manage and improve skills based on experience.
- **Context and knowledge:** help agents understand the project, its code, previous decisions and ongoing work.
- **Extended capabilities:** give agents access to browsers, desktops, terminals, documents and external tools.
- **Execution management:** start, supervise, interrupt, resume and recover work.
- **Verification:** check results against requirements, collect evidence and identify what remains unverified.
- **Extensibility:** connect different agents, tools, plugins and execution environments.

## How it works

The design is organised around two operating modes, neither fully implemented yet:

- **Embedded mode:** enhance your existing coding agent with additional skills, workflows, context and tools.
- **Managed mode:** let 7codagents-orch coordinate and supervise engineering tasks across one or more agents.

In that design, agents can use tools directly or delegate specialized tasks to other agents when needed.

Both modes are intended to keep the engineer in control of important decisions and permissions.

## Design principles

- Work with existing coding agents.
- Use deterministic logic where possible and AI where useful.
- Keep things configurable, composable and extensible.
- Prefer simple solutions over unnecessary orchestration.
- Verify results rather than relying on agent claims.
- Learn from previous work and improve over time.
- Run locally without requiring a hosted control plane.

## Development status

**Early development — P0.4 isolation boundary validated in a Docker dev container; live host preflight available, live success pending**

Currently implemented:

- Mission management and task dependency validation.
- Persistent state and event history using SQLite.
- Simulated agent execution and fake-host mission runs.
- Disposable Git workspaces for trusted fixtures.
- Process supervision, deadlines and cancellation.
- Persistent execution attempts, crash reconciliation and durable host observations.
- Bounded host payload policy with digest-by-default content and spooled event delivery.
- Claude Code and Codex host adapters behind the Host port, requiring a verified isolation boundary and deadline; exercised only against deterministic stubs so far.
- Opt-in local isolation (`mission run --isolate`) and explicit gated native mission runs (`--native-opt-in`), both requiring a probed isolation boundary.

Neither native adapter is verified against a live service: `mission run`
reaches them only through explicit non-default `--native-opt-in` with a
prompt, deadline and verified isolation boundary, and deterministic
injected-host tests are the only successful-execution evidence. Earlier
owner-authorized live smoke attempts failed before a successful turn (expired
Claude login; Codex usage limit and a read-only `CODEX_HOME` requirement), so
no live success is claimed. Codex runs now copy a configured state source
into a fresh disposable per-run writable directory outside the workspace and
remove it afterward; state is not kept across runs. The live harness offers a
free local `--check` preflight (observed pass in the Docker dev container with
temporary fake Codex state; unsupported on the host where `bwrap` cannot map
uids), and `ORCH_VERIFY_ISOLATION=1 ./scripts/verify-isolation.sh`
reproducibly checks local `--isolate` boundary behavior where `bwrap` works.
The repository ships a Docker dev container (`.devcontainer/`) with Go, Git
and `bubblewrap`; its `runArgs` grant `SYS_ADMIN` and disable the default
AppArmor/seccomp profiles so nested `bwrap` works, so it is a development
environment rather than a hardened security boundary. Agent CLIs and
credentials are operator-provided and not baked into the image. Real
bubblewrap filesystem-write confinement was validated in that dev container;
it does not isolate the network and leaves the host root readable. Resume is
stub-tested only and local workspaces remain file coordination rather than a
sandbox; external capabilities and independent verification are not yet
implemented.

Follow the [engineering progress](docs/socle.md) and [verification records](docs/verification/) for details.

## Getting started

```bash
git clone https://github.com/Y4NN777/7codagents-orch.git
cd 7codagents-orch

./scripts/bootstrap.sh
./scripts/check.sh
./var/bin/orch doctor
```

Requires Linux, Go 1.22+, Git and Bash. See the [CLI documentation](docs/CLI.md) for available commands and current limits.

## Documentation

- [Product Requirements](docs/01-PRD.md)
- [Software Requirements](docs/02-SRS.md)
- [System Design](docs/SYSTEM_DESIGN.md)
- [Software Architecture](docs/ARCHITECTURE.md)
- [Engineering Decisions](docs/socle.md)

## Contributing

Contributions, ideas, discussions and technical feedback are welcome.

See [CONTRIBUTING.md](CONTRIBUTING.md), [AGENTS.md](AGENTS.md) and [AI_USAGE.md](AI_USAGE.md).

## License

Pending a licensing decision.
