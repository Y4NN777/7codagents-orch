# Foundation (socle): scope and decisions

Revision 0.1 — this file records what the foundation is, which decisions are
settled, which are deliberately open, and what evidence exists. It is not a
claim that the product works: P0.1 is a bootstrap, not a mission.

## Scope of the socle

The socle is the smallest base the first real increment (B, managed feature
mission) can build on without rework:

- repository identity, module path and preserved history;
- Go module, CLI entry point and versioned output envelope;
- the host port and one deterministic fake host;
- versioned JSON contracts for mission, event and verification receipt;
- pure-Bash setup/verification scripts with one check entry point;
- a disposable fixture repository with acceptance and regression checks;
- CI, contribution, security and AI-provenance rules;
- named responsibility directories that hold a README until a slice uses them.

The socle itself does not implement a sandbox, real Claude/Codex adapters, a
policy engine, ontology or evaluations. The SQLite store and the disposable
workspace supervisor arrived in P0.2–P0.3 (ADR-013 to ADR-016); the remaining
items are described in `docs/` and must not be scaffolded empty.

## Decisions

Status values: **accepted** (decided now), **open** (decided when the first
consumer exists), **provisional** (accepted for the socle, revisit with evidence).

| ID | Decision | Status | Rationale |
|---|---|---|---|
| ADR-001 | SQLite is the local store, with the pure-Go `modernc.org/sqlite` driver (v1.35.0, WAL, `synchronous=FULL`, foreign keys, one writer). | accepted | Bounded spike: `modernc` v1.64 built and ran with `CGO_ENABLED=0` in 20.7 s (9.7 MB); `mattn/go-sqlite3` needed CGO to build and panicked in a CGO-free binary. v1.35.0 is pinned because v1.36+ requires Go 1.23 and the module targets Go 1.22. No independent security review of the driver; revisit on toolchain upgrade. |
| ADR-002 | Hosts are reached through a Go port (`internal/host`); a deterministic fake host establishes behavior before any paid real host. | accepted | Domain code must not import provider types; deterministic tests come before spend. |
| ADR-003 | First-party code is Go (standard library preferred) plus pure Bash for scripts; no Node/Python/Bun runtime for first-party code. | accepted | Matches AGENTS.md and keeps the toolchain small. |
| ADR-004 | Workflow representation (tasks, dependencies, gates) is decided by implementing the first real case, not in advance. | open | A schema without a consumer is speculative. |
| ADR-005 | Contracts are versioned JSON Schema documents in `schemas/`, validated with invalid-payload fixtures. | accepted | Language-neutral, testable, stable for machine output. |
| ADR-006 | Project licensing is undecided; no upstream code may be copied before a licence and NOTICE review. | open | Blocks reuse, not first-party code; owner decision. |
| ADR-007 | Canonical identity: module `github.com/Y4NN777/7codagents-orch`, repository name `7codagents-orch`, history preserved rather than squashed. | accepted | One name across module, docs and remote; history is audit material. |
| ADR-008 | AI assistance is disclosed per pull request (level 1) and as one dated file per record under `docs/ai-usage/` for large changes (level 2); the index in `AI_USAGE.md` is generated and checked. | accepted | Avoids a shared append log that conflicts on every PR. |
| ADR-009 | Responsibility directories (`agents/`, `skills/`, `workflows/`, `policies/`, `contracts/`, `ontology/`, `hooks/`, `adapters/`, `profiles/`, `evals/`) contain a README only until a slice consumes them. | provisional | Keeps intent visible without empty Go packages; revisit if a README rots. |
| ADR-010 | One verification entry point, `scripts/check.sh`, is the contract for local runs and CI; CI only calls it. | accepted | A second check path would drift from the first. |
| ADR-011 | CLI exit status is separate from mission status: 0 ok, 1 failed, 2 usage, 3 blocked, 4 unsupported, 5 inconsistent; JSON output is versioned. | provisional | Codes are implemented and tested; revisit when mission states are implemented. |
| ADR-012 | Exit status is not evidence: a verification record must name commands, revision and observed output. | accepted | AGENTS.md work protocol 5; applies to AI output too. |
| ADR-013 | A mission transition and its event commit in one transaction, guarded by an optimistic revision; a rejected write leaves no state or journal trace. Event sequences are per mission. | accepted | Makes FR01/FR13 restart and stale-write behavior testable; one local writer keeps ordering simple. |
| ADR-014 | Tasks and their dependencies are stored with the mission; the graph is validated on insert and on demand, returning a deterministic topological order. | accepted | P0.2 acceptance needs FR03; workflow representation (ADR-004) stays open beyond this minimal graph. |
| ADR-015 | A disposable workspace is a Git-initialised copy of an explicit source tree at an explicit path (`--source`, `--workspace`); it is kept after every recorded outcome (ADR-016 removes a fresh copy only when setup fails before an attempt exists). It is file coordination, not a sandbox: it does not isolate processes, network or credentials. A worker runs synchronously in its own process group with a minimal environment; timeout and SIGINT/SIGTERM terminate the group with SIGTERM, then SIGKILL after a grace period. Identity is `boot_id:starttime` from `/proc`; missing, mismatched or zombie processes are dead, and unreadable process state is unknown. Outcomes `exited`, `failed`, `timed_out`, `cancelled`, `signaled` map to `Verifying`, `Failed`, `Failed`, `Cancelled`, `Failed`; `lost` is only set by reconciliation and maps to `Interrupted`. Liveness checks and `--force` follow ADR-016; the CLI exits 0 for a clean exit, 1 for failed/timed_out/signaled, 2 for usage, 3 for refusal/cancellation and 5 for lost/unverifiable/stale state. | accepted | Keeps P0.3 honest and testable without claiming isolation; the store owns its outcome type so persistence does not import process supervision. |
| ADR-016 | P0.3 audit hardening: Git baseline commands use a clean allowlisted environment; canonical paths reject symlinked roots and overlap; `.orch` and `.orch-workspace` are reserved; all copied files are force-added and modes are restored after umask; the workspace marker is verified before removal. The supervisor arms its timeout at spawn, passes a context to `OnStart`, signals the direct child as well as its group, bounds the post-SIGKILL wait, and cleans remaining group members after any exit. Liveness is tri-state (`alive`, `dead`, `unknown`); reconciliation refuses `alive` (exit 3) and `unknown` or an unrecorded PID (exit 5 `attempt_unverifiable`) unless `--force` is explicit, and never force-closes a live process. At most one attempt is active per mission: generic transitions are refused while an attempt is active, and `mission run` accepts any state with an edge to `Running` (`Ready`, `Verifying`). Results are validated for outcome/code/signal consistency and schema v3 enforces integrity. Human mode prints a minimal text rendering for every command; `--json` is unchanged. | accepted | Closes the concrete P0.1–P0.3 audit findings without claiming a sandbox, workload isolation or worker-output verification. |

## Evidence

- `docs/verification/P0.1.md` — bootstrap evidence, SHAs, observed results,
  limits.
- `docs/verification/P0.3-audit.md` — post-P0.3 audit hardening evidence.
- `scripts/check.sh` — gofmt, `go vet`, `go test -race`, build, `doctor`, shell
  syntax, fixture acceptance and regression, AI index freshness.
- `.github/workflows/check.yml` — runs the same script on push and pull
  request.
- `docs/ai-usage/` — material AI assistance and its unverified risks.

The accepted decisions above are also written to the local gstack decision log
(`gstack-decision-log`, searchable with `gstack-decision-search`); that log
lives in the gstack state root, not in this repository.

## Next step

P0.2 is implemented and verified in `docs/verification/P0.2.md`: mission store,
optimistic transitions, append-only event journal and DAG validation. ADR-004
(workflow representation) remains open. P0.3 adds the disposable Git
workspace, the supervisor, cancellation and crash reconciliation; its audit
hardening is verified in `docs/verification/P0.3-audit.md`.
