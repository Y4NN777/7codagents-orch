# Product requirements

Revision 0.6 — 13 December 2026

## Purpose

7codagents-orch helps engineers use coding agents throughout software development. It provides reusable procedures, coordinates work across agents, preserves project context and checks results before delivery. It works with existing agents rather than replacing their reasoning models.

Today, engineers often repeat instructions, reconstruct context between sessions, coordinate concurrent changes manually and verify results after agents claim completion. The system should reduce that effort while keeping the engineer in control of important decisions.

## Users

Individual developers, maintainers, engineering teams and operators of automated development environments. A developer can use it from an existing coding agent or run missions through its own interface. Teams can share procedures and knowledge while retaining project-specific permissions.

## Scope

| Area | Expected capability |
|---|---|
| Project setup | Configure standards, roles, tools, profiles and project instructions; inspect and repair installations. |
| Product and design | Clarify needs, investigate assumptions, compare designs, record decisions and review plans. |
| Development | Implement, debug, refactor and migrate code; coordinate dependent and parallel tasks. |
| Research | Search sources, inspect repositories, evaluate claims and retain references and conclusions. |
| Testing and review | Run automated tests, independent reviews, security checks, browser and UI tests; reproduce defects and verify fixes. |
| Infrastructure and delivery | Infrastructure changes, CI checks, release documentation, readiness reports, PRs, integration queues, deployment and rollback under granted authority. |
| Skills | Discover, install, create, edit, test, share, update, disable, lock, archive and restore reusable procedures; learn from completed work. |
| Context and knowledge | Retrieve project instructions, decisions, prior sessions, code structure and relevant knowledge without repeatedly loading everything. |
| Execution | Start, supervise, interrupt, resume and schedule work; select agents, models, environments and resource limits. |
| Interfaces | CLI, interactive terminal, existing coding agents, optional desktop and messaging integrations, remote control and notifications. |
| Extensions | Tool and plugin registry, MCP, external skill sources, configurable execution backends and import/export. |
| Evaluation | Compare results with ordinary agent execution, inspect traces, measure cost, quality and human effort, improve or retire ineffective procedures. |

The skill system is a product capability in its own right, not just a directory of prompts. Engineers must be able to manage their procedures without losing local changes, and agents must be able to propose improvements based on experience.

## External agent and capability infrastructure

A coding agent can delegate a bounded engineering task to an auxiliary agent (mode A), or invoke an external operational capability directly (mode B). Both modes are required product capabilities and can be combined in one mission. Direct invocation must not require a second reasoning model for operations that can be executed deterministically.

Reusable environments may provide browser automation, graphical desktop interaction, terminal execution, file exchange, document manipulation, research, host connectivity and extensible tools. The orchestrator discovers available capabilities and exposes only those granted to the calling agent. Existing coding agents remain the primary engineering actors; the external runtime is optional at installation and replaceable. Neither delegation nor a tool response transfers authority over mission completion, approvals or delivery.

## Engineering principles

The engineer retains authority over consequential actions. Software enforces invariants where feasible; the model reasons within those constraints. Prefer the simplest execution strategy that satisfies the goal, compose capabilities rather than forcing a fixed hierarchy, and assess success by observable results rather than completed steps. Keep production and independent verification separate where risk warrants it. Context and knowledge must remain scoped and traceable. Use open standards, keep the local installation useful without hosted services, and evaluate additions against simpler alternatives.

## Boundaries

The first-party implementation uses Go and Bash. The product runs locally without requiring a hosted control plane. External tools may have their own runtimes. Local, self-hosted and distributed execution are within the product direction; the first implementation is local.

General-purpose tool access, messaging, voice and scheduled work are supported through integrations where useful for engineering. Building a new foundation model or reimplementing every external application is outside scope. Organization is configurable; no fixed team hierarchy is mandatory.

## Representative uses

- A developer asks an existing coding agent to review a change using the appropriate procedure.
- A maintainer specifies a feature, approves the important decisions once and receives a tested patch with known limitations.
- Several agents implement dependent changes in separate workspaces and deliver them for integration.
- An engineer interrupts a mission, resumes it later and reviews what was completed and what remains.
- An agent learns a repeatable debugging procedure, proposes a skill update and evaluates it before it is adopted.
- A team schedules repository checks, receives reports and investigates failures without granting blanket deployment authority.

An engineer can combine native implementation, direct browser inspection and an auxiliary investigation against the same revision, then independently verify the resulting artifact. An unavailable provider is reported explicitly; ordinary native work remains usable.

## Success measures

Compare matched tasks with and without the system: acceptance success, regressions, missed checks, human interventions, repeated context, elapsed time, model cost, recovery success and coordination failures. For skills also measure discovery accuracy, adherence and improvement over the previous version. Establish baselines before setting numerical targets. A successful demonstration is not evidence of a general improvement.
