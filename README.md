# 7codagents-orch

Deterministic & programmable software engineering / coding agent orchestration layer (opinionated). The product direction, requirements and architecture are in [`docs/`](docs/); the working agreement is [`AGENTS.md`](AGENTS.md).

**Status:** P0.2. Missions, tasks and events are persisted in SQLite with optimistic transitions and DAG validation. No real Claude/Codex adapter, supervisor or sandbox is implemented, so no mission has executed an agent yet. Nothing here demonstrates a completed mission or an improvement over direct agent execution.

Design v0.6 retains native coding agents and adds an optional external operational infrastructure. It supports both auxiliary agent delegation (A) and direct typed capability invocation (B), including browser, desktop, terminal, files and documents. Agent Zero is the initial provider selected for integration experiments. Neither mode is implemented or verified yet. The Go/Bash core remains responsible for mission state, policy and independent evidence.

Foundation and decisions: [`docs/socle.md`](docs/socle.md). Continue with P0.3 of the first managed feature mission (increment 1, previously B); integration spikes A and B may run independently in disposable environments.

## Current engineering work

P0.3 starts with disposable Git workspace preparation and durable ownership,
then adds bounded process supervision, cancellation and crash reconciliation
(FR02, FR08, FR14). The implementation plan and acceptance checks are in
[`docs/P0.3-PLAN.md`](docs/P0.3-PLAN.md). These are planned capabilities;
the P0.1/P0.2 verification records remain the evidence for the existing code.

Development and verification can run in a project VM. Keep the mounted project
scope explicit, prepare the Go/Bash toolchain first, and run
`./scripts/check.sh` inside that environment. VM availability alone does not
prove the worker restrictions required by FR07.

## Layout

```text
cmd/orch/                 CLI entry point
internal/cli/             command dispatch, JSON envelope, exit codes
internal/mission/         lifecycle states, transitions, goal and DAG rules
internal/store/           durable state port
internal/store/sqlite/    SQLite adapter (pure-Go driver, ADR-001)
internal/host/            host port and normalized events
internal/host/fake/       deterministic fake host (success/failure/crash/timeout)
schemas/                  versioned JSON contracts (mission, event, receipt)
scripts/                  bootstrap, verification, AI index and shared Bash conventions
tests/fixtures/feature-repo/  deterministic feature with acceptance + regression checks
tests/mission-smoke.sh    independent P0.2 acceptance through the CLI
docs/                     PRD, SRS, system design, architecture, historical research
docs/verification/        increment evidence records
docs/ai-usage/            one AI-use record per file, indexed into AI_USAGE.md
agents/ skills/ workflows/ policies/ contracts/ ontology/ hooks/ adapters/ profiles/ evals/
                          reserved responsibility map: README only, no code yet
.github/workflows/        CI running scripts/check.sh on push and pull request
```

Reserved directories state their purpose and status in a README and stay empty of code until a slice needs them. Contributions follow [`CONTRIBUTING.md`](CONTRIBUTING.md); report vulnerabilities per [`SECURITY.md`](SECURITY.md).

## Commands

```bash
./scripts/bootstrap.sh
./scripts/check.sh
./var/bin/orch version
./var/bin/orch doctor
./var/bin/orch host list
./var/bin/orch host simulate --mission M-001 --assignment A-001 --scenario success

# mission state (writes .orch/state.db; override with --db PATH or ORCH_DB)
./var/bin/orch mission create --id M-001 --goal "ship the greeting" \
  --criterion "C-1:acceptance passes"
./var/bin/orch mission transition --id M-001 --to Ready --expect 1
./var/bin/orch mission task add --id M-001 --task T-0
./var/bin/orch mission task add --id M-001 --task T-1 --needs T-0=greeting.txt
./var/bin/orch mission dag --id M-001
./var/bin/orch mission events --id M-001
```

Add `--json` before the command for the machine envelope:

```json
{"schema_version":"1","ok":true,"result":{}}
```

stdout is machine output; diagnostics go to stderr. Exit codes: `0` success, `1` operation failed, `2` invalid usage/config, `3` blocked/approval required, `4` unsupported capability, `5` inconsistent/uncertain state. A simulated failing run still exits `0` because the simulation succeeded; the run outcome is reported separately.

## Fake host scenarios

`success`, `failure`, `crash`, `timeout`. The adapter reports `resume` as `unsupported` and returns a typed error, rather than pretending a safe resume. Timestamps and sequences are deterministic, so tests compare exact values. The fake host executes nothing: it returns normalized events only.

## Fixture repository

`tests/fixtures/feature-repo` is a small Bash feature (`greet.sh`) with prewritten acceptance checks (`tests/acceptance.sh`) and an unrelated regression check (`tests/regression.sh`). It is a plain directory; the P0.3 workspace manager will copy and `git init` disposable instances before missions run against it.

## Mission state

States and accepted edges follow `docs/SYSTEM_DESIGN.md`: `Draft → Ready → Running → {WaitingApproval, Verifying, Interrupted, Blocked, Failed, Cancelled}`, with the documented returns. Entering `Interrupted`, `Blocked`, `Failed` or `Cancelled` requires `--reason`. A transition and its `mission.transitioned` event commit together; `--expect` is an optimistic revision check and a stale write exits `5` without touching state or journal. Task dependencies must form a DAG, validated when a task is added and by `mission dag`.

## Non-goals in P0.2

- No disposable Git workspace, process supervision, cancellation or crash reconciliation (P0.3).
- No wiring from a mission assignment to the fake host; `host simulate` is still a standalone command.
- No approval gate before `Ready`/`Running` and no independent verifier receipts (P0.5).
- No real host adapter, conformance run or token/cost accounting (P0.4).
- No external provider deployment, delegation or direct capability bridge; the two integration spikes are pending.
- No sandbox claim: worktrees are not isolation.
- No push, merge, publish or deployment by the runtime.

## AI use and provenance

Material AI assistance is disclosed per [`AI_USAGE.md`](AI_USAGE.md): level 1 in the pull request, or level 2 as a dated record under [`docs/ai-usage/`](docs/ai-usage/). `scripts/ai-usage.sh` regenerates the record index and `scripts/check.sh` fails when it is stale. AI output is an untrusted proposal: only observed commands and evidence support a claim.

## License

Project license is undecided (ADR-006). Resolve licensing before reusing or redistributing external code. The proposed provider integration does not incorporate upstream code in the first-party core.
