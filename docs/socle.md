# Foundation (socle): scope and decisions

Revision 0.3. Aligned with design v0.6 and local fixture artifact `49bb7c4`. This file records decisions and implementation evidence, not claims of completed product behavior.

## Scope of the socle

The socle supports the first managed feature mission (increment 1, previously called B):

- repository identity, module path and preserved history;
- Go module, CLI entry point and versioned output envelope;
- host port and deterministic fake host;
- versioned JSON contracts for mission, event and verification receipt;
- pure-Bash setup and verification scripts with one check entry point;
- fixture repository with acceptance and regression checks;
- CI, contribution, security and AI-provenance rules;
- responsibility directories documented until a slice consumes them;
- SQLite mission store, optimistic state transitions, per-mission event journal and task DAG validation (P0.2).
- Disposable exported-snapshot workspaces, bounded Linux fixture processes and durable run observations (P0.3).
- Controller ownership, cancellation requests and crash reconciliation without automatic replay (P0.3).

Not implemented: worker sandbox, real Claude/Codex adapters, dependency-aware task dispatch, approval policy, independent verifier receipts, ontology, evaluations, external agent delegation or direct capabilities. Local fixture execution is advisory and requires explicit consent; it does not establish a completed feature mission.

## Decisions

**accepted**: settled direction; **open**: unresolved; **provisional**: selected for an experiment, subject to evidence.

| ID | Decision | Status | Rationale |
|---|---|---|---|
| ADR-001 | SQLite with `modernc.org/sqlite` v1.35.0, WAL, `synchronous=FULL`, foreign keys, one writer. | accepted | P0.2 driver spike: modernc v1.64 built and ran CGO-free in 20.7 s (9.7 MB); mattn needed CGO for a working binary. The selected version retains Go 1.22 compatibility. Crash durability and independent driver security review remain unverified. |
| ADR-002 | Hosts use `internal/host`; deterministic fake host before paid real hosts. | accepted | Domain independence and deterministic tests. |
| ADR-003 | First-party Go and pure Bash; no mandatory Node/Python/Bun runtime. | accepted | Small toolchain. External providers may use their own runtimes. |
| ADR-004 | Decide workflow representation using the first real consumer. | open | Avoid speculative schema. |
| ADR-005 | Versioned JSON Schema contracts in `schemas/`, with invalid-payload fixtures. | accepted | Language-neutral and testable. |
| ADR-006 | Project licence undecided; no upstream code copied before licence and NOTICE review. | open | Owner decision; does not block first-party implementation. |
| ADR-007 | Canonical identity `github.com/Y4NN777/7codagents-orch`; preserve history. | accepted | One identity and auditable history. |
| ADR-008 | AI disclosure per PR or dated record with generated index. | accepted | Reviewable provenance without shared-log conflicts. |
| ADR-009 | Responsibility directories contain README only until needed. | provisional | No unused Go packages. |
| ADR-010 | `scripts/check.sh` is the verification entry point for local runs and CI. | accepted | Prevent divergent checks. |
| ADR-011 | CLI exit status separate from mission status; 0 ok, 1 failed, 2 usage, 3 blocked, 4 unsupported, 5 inconsistent. Versioned JSON. | provisional | Existing tests cover current commands; revisit with real execution. |
| ADR-012 | Exit status alone is not evidence; record revision, commands and observed output. | accepted | AI assertions do not establish results. |
| ADR-013 | Transition and event commit atomically with optimistic revision; rejected writes leave no state or journal change. Sequence per mission. | accepted | P0.2 state and journal semantics. |
| ADR-014 | Persist task dependencies; validate DAG on insertion and on demand with deterministic order. | accepted | P0.2 partial FR03 coverage; ADR-004 remains open. |
| ADR-015 | Agent Zero is the initial optional external provider. | accepted | Reuse its operational infrastructure without replacing the core or native coding agents. |
| ADR-016 | Support both A (auxiliary delegation) and B (direct invocation without auxiliary model for deterministic operations). | accepted | Complementary use cases; no silent fallback. |
| ADR-017 | 7 owns mission state, policy, resource accounting and verification; the provider owns its native runtime. | accepted | Single authority for mission outcomes; provider output is an observation. |
| ADR-018 | Integrate via ports and adapters, without mandatory fork or Python in the first-party core. | accepted | Preserve native hosts and allow alternative providers. A separately packaged upstream extension may be evaluated. |
| ADR-019 | Dedicated, version-pinned Docker environment for initial integration experiments. | provisional | Reuse existing distribution; measure isolation, resource use and lifecycle. No privileged host access by default. |
| ADR-020 | Direct bridge protocol and implementation. | open | Compare supported runtime API, separately packaged extension and direct protocol access; prove no auxiliary model invocation. |
| ADR-021 | External operation cancellation, isolation, leases and recovery guarantees. | open | Require negative and interruption tests; unsupported mandatory controls refuse execution. |
| ADR-022 | P0.3 uses exported snapshot copies and independent Git repositories, Linux process groups, a kernel controller lock and SQLite run records. | accepted for trusted fixtures | Bounded copy avoids sharing repository state; process groups improve child cleanup over killing only the leader. Boot/PID/start identity is inspected before recovery signals. SQLite keeps mission changes and run observations in one authoritative transaction. Advisory consent is mandatory; unsupported isolation and task dispatch are refused. |

## Evidence

- `docs/verification/P0.1.md`: bootstrap evidence and limits.
- `docs/verification/P0.2.md`: 55 reported passing tests, race detector, CLI acceptance, driver spike and limitations; artifact `6fde9ae`.
- `docs/verification/P0.3.md`: independent per-commit snapshots in a 2 GiB devvm, actual controller SIGKILL, no-replay checks, common verification and race detector; code artifact `49bb7c4` includes the expired-intent regression fix.
- `.github/workflows/check.yml`: invokes the common `scripts/check.sh` entry point.
- `docs/ai-usage/`: provenance and unverified risks.

The v0.6 document revision did not establish provider support. P0.3 adds local fixture evidence only; neither record covers external provider integration or improvement over direct agent execution.

## Next step

Continue with native host conformance in P0.4 using the local supervision and recovery boundary. Run disposable integration spikes A and B before selecting a provider bridge; capture actual session and termination semantics, tool schemas, artifact exchange and provider version. Resolve ADR-020/021 from those observations. P0.5 enforces policy and verification; P0.6 exercises the first mixed-mode mission. Retain the full capability vision and claim only observed guarantees.
