# 7codagents-orch

**Coordinate coding agents. Keep control of the work.**

7codagents-orch is being built to help you turn engineering requests into
checked results using your existing coding agents. It keeps the goal,
instructions, work in progress and verification together, so you spend less
time repeating context and coordinating sessions by hand.

## What you will be able to do

- Reuse skills and workflows for research, design, implementation, testing
  and review.
- Give a task to one agent, or coordinate several when the work benefits
  from it.
- Interrupt work and pick it up later with its history and remaining tasks.
- Review a tested change with its evidence and known limits before authorizing
  delivery.

Use it from an existing coding agent or launch a managed mission. The intended
experience stays local and works without a hosted control plane. Optional
integrations will let agents delegate bounded tasks or call tools directly,
including browser, desktop, terminal, file and document capabilities.

## What works today

**Early development: not yet ready to run a feature mission with a real agent.**
The current CLI records missions, dependencies and history, and simulates host
outcomes. Disposable workspace preparation has been implemented and tested.
Process supervision and recovery are in progress. Real coding-agent adapters,
approval enforcement and external tool integrations are still ahead.

## Explore or contribute

- [Current commands](docs/CLI.md): try the available build.
- [Product direction](docs/01-PRD.md): the intended uses and boundaries.
- [Contributing](CONTRIBUTING.md): setup and verification.
- [Engineering progress](docs/socle.md): decisions and implementation evidence.

Read [AGENTS.md](AGENTS.md) before changing the project. Material AI assistance
is disclosed in [AI_USAGE.md](AI_USAGE.md). The project license is not yet
decided; see [ADR-006](docs/socle.md).
