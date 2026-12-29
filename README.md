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

**Early development — [P0 complete](docs/socle.md).** The first managed feature mission passed on Linux with Claude Code and Codex.

Currently implemented:

- Mission management and task dependency validation.
- [Local workflows](docs/CLI.md#local-workflow-checks), [isolated provider fixtures](docs/CLI.md#optional-process-provider) and [one-time scheduling](docs/CLI.md#one-time-scheduling-and-supervision).
- [Scoped mission memory](docs/CLI.md#scoped-mission-memory) and [offline skill comparisons](docs/CLI.md#matched-skill-evaluation).
- [Coordinated local tasks](docs/CLI.md#coordinated-local-assignments) with bounded parallelism and verified dependencies.
- [Portable skills](docs/CLI.md#portable-skill-discovery) with local search, reviewed installation, locks, transfer and restoration. [Offline discovery checks](skills/README.md#native-discovery-experiment) cover Claude Code and Codex.
- [Scoped mission policies](policies/README.md) and a [first offline mixed mission](docs/verification/P0.6-mixed.md) with a simulated child and a direct file check.
- [Matched Claude Code and Codex trials](docs/verification/P0.6-native.md) with independent checks and cost records.
- [Durable controller restart](docs/CLI.md#durable-controller-restart) with [two-hour trials](docs/verification/durable-context.md), [mission graphs](docs/CLI.md#mission-knowledge-graph) and [cost-aware selection](docs/CLI.md#cost-aware-selection).
- [Token budgets, profiles, skills and Go imports](docs/CLI.md#token-budgets-and-local-context) with [native session measurements](docs/verification/session-context.md).
- [Adaptive Markdown, JSON and TOON context](docs/CLI.md#adaptive-context) and [long native trials](docs/verification/adaptive-context.md).
- [Claude Code to Codex handoffs](docs/verification/P1-P7-native.md) with matched JSON and TOON context measurements.
- [Independent checks and receipt approval](docs/CLI.md#verify-and-approve-a-trusted-local-fixture) for trusted local and simulated missions.
- [Isolated verification](docs/CLI.md#verify-native-working-files) of native working files on supported Linux hosts.
- Persistent state and event history using SQLite.
- Simulated agent execution and fake-host mission runs.
- Disposable Git workspaces for trusted fixtures.
- Process supervision, deadlines and cancellation.
- Persistent execution attempts, crash reconciliation and durable host observations.
- Bounded host payload policy with digest-by-default content and spooled event delivery.
- Claude Code and Codex host adapters behind the Host port, requiring a verified isolation boundary and deadline.
- Opt-in local isolation and gated native mission runs.

The [Codex](docs/verification/P0.4-codex-live.md) and [Claude Code](docs/verification/P0.4-claude-live.md)
records each cover one live launch and resume pair. Native mission runs
still require explicit opt-in. The CLI cannot resume a mission through a
native adapter. The native worker boundary restricts filesystem writes while leaving the
network accessible and host root readable. The development container relaxes Docker
security profiles to enable nested isolation.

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
