# 7codagents-orch

**An opinionated, programmable orchestration layer for AI agents and assistants across the software development lifecycle.**

7codagents-orch helps engineers coordinate agents, manage long-running missions and build their own ways of working with AI, from exploring an idea to maintaining a running system.

## Philosophy

Software engineering is open-ended. Requirements evolve, knowledge accumulates and decisions change. An orchestration system should give engineers room to adapt while keeping the work verifiable.

- **Open-ended by design.** Define your own missions, workflows, roles and capabilities.
- **Deterministic where it matters.** Make permissions, budgets and acceptance checks explicit.
- **Native by default.** Use agents through their own tools and ecosystems.
- **Context-aware.** Carry knowledge and decisions across tasks and sessions.
- **Cost-conscious.** Treat time, tokens and compute as engineering resources.
- **Human-directed.** Decide what to delegate, when to intervene and what counts as done.

## What can you build?

A personal engineering assistant, a team of agents reviewing a design, or a recurring maintenance workflow. For example, one agent can investigate a regression, another can propose a fix, and a pinned test can check the result before you approve it.

## How it works

```mermaid
flowchart TD
    H[Engineer] --> M[Missions and goals]
    M --> O[7codagents-orch]
    O --> A[SDLC agents and AI assistants]
    O --> C[Context, memory and skills]
    O --> P[Policies, budgets and verification]
    A --> CC[Claude Code]
    A --> CX[Codex]
    O -.-> B[7orchbridge]
    B --> AZ[Agent Zero]
    AZ --> T[Tools and runtime capabilities]
```

The orchestrator coordinates work and verifies results. Agents retain their native capabilities. The optional [7orchbridge](https://github.com/Y4NN777/7orchbridge) integration connects to [Agent Zero](https://github.com/agent0ai/agent-zero) for direct tool use and agent delegation.

## Getting started

On Linux with Go 1.22 or later, Bash and Git, run the following commands.

```bash
git clone https://github.com/Y4NN777/7codagents-orch.git
cd 7codagents-orch
./scripts/bootstrap.sh
```

[Try a mission without a provider](docs/FIRST-MISSION.md) or explore the [CLI reference](docs/CLI.md).

## Status

Under active development. Claude Code and Codex are available for local experimentation. Native runs can incur charges. Review the [execution boundaries](SECURITY.md) first. Agent Zero integration and distributed workflows are still being qualified.

Built with Go, Bash and SQLite.

## Documentation

[Product vision](docs/01-PRD.md) · [Requirements](docs/02-SRS.md) · [System design](docs/SYSTEM_DESIGN.md) · [Architecture](docs/ARCHITECTURE.md) · [Implementation status](docs/implementation.md) · [Contributing](CONTRIBUTING.md)
