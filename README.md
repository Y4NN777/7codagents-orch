# 7codagents-orch

**A deterministic and programmable orchestration layer for software engineering agents.**

7codagents-orch is designed to make coding agents more capable, reliable and easier to work with throughout the software development process.

It builds on existing coding agents such as Claude Code and Codex, giving them better ways to work, collaborate, use tools, manage context and verify their results.

Built with Go and Bash. Local-first, self-hostable and extensible.

## Why 7codagents-orch?

Building software involves much more than writing code. It requires understanding problems, making decisions, designing systems, testing, reviewing, delivering and maintaining them.

Coding agents can help with these activities, but managing their instructions, context, tools and interactions often requires considerable manual effort.

7codagents-orch aims to simplify this without taking control away from the engineer or replacing existing coding agents.

## What it brings

- **Software engineering:** skills and workflows for research, design, development, testing, review and delivery.
- **Agent orchestration:** assign tasks, coordinate agents, manage dependencies and run work in parallel when needed.
- **Skills:** discover, create, share, manage and improve skills based on experience.
- **Context and knowledge:** help agents understand the project, its code, previous decisions and ongoing work.
- **Extended capabilities:** give agents access to browsers, desktops, terminals, documents and external tools.
- **Execution management:** start, supervise, interrupt, resume and recover work.
- **Verification:** check results against requirements, collect evidence and identify what remains unverified.
- **Extensibility:** connect different agents, tools, plugins and execution environments.

## How it works

7codagents-orch is designed around two operating modes:

- **Embedded mode:** enhance your existing coding agent with additional skills, workflows, context and tools.
- **Managed mode:** let 7codagents-orch coordinate and supervise engineering tasks across one or more agents.

Agents can use tools directly or delegate specialized tasks to other agents when needed.

Both modes keep the engineer in control of important decisions and permissions.

## Design principles

- Work with existing coding agents.
- Use deterministic logic where possible and AI where useful.
- Keep things configurable, composable and extensible.
- Prefer simple solutions over unnecessary orchestration.
- Verify results rather than relying on agent claims.
- Learn from previous work and improve over time.
- Run locally without requiring a hosted control plane.

## Development status

**Early development — P0.3 integrated; P0.4 in progress**

Currently implemented:

- Mission management and task dependency validation.
- Persistent state and event history using SQLite.
- Simulated agent execution.
- Disposable Git workspaces for trusted fixtures.
- Process supervision, deadlines and cancellation.
- Persistent execution attempts and crash reconciliation.
- A Claude Code host adapter behind the Host port, tested only against a deterministic stub so far.

The Claude adapter is not yet wired into mission execution or verified against
a live service. Codex, resume, sandboxing, external capabilities and
independent verification are not yet implemented.

Follow the [engineering progress](docs/socle.md) and [verification records](docs/verification/) for details.

## Getting started

```bash
git clone https://github.com/Y4NN777/7codagents-orch.git
cd 7codagents-orch

./scripts/bootstrap.sh
./scripts/check.sh
./var/bin/orch doctor
```

See the [CLI documentation](docs/CLI.md) for available commands.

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
