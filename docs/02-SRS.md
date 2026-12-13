# 7software-agent-orch — Software Requirements Specification

**ETF baseline · Revision 0.3 · 2026-12-13**

ETF Frame. Describe externally observable behavior and guarantees. FR IDs are preserved from v0.2. Proposed checks are not results. Architecture is in [System Design](03-System-Design.md).

## 6. Functional requirements

| ID | Requirement | Acceptance indication |
|---|---|---|
| FR01 | Record goals, constraints, acceptance criteria and mission revisions | Restart restores exact approved goal |
| FR02 | Create, inspect, execute, pause/cancel and resume missions | State and reason visible; interruption test passes |
| FR03 | Declare task dependencies and output contracts | Dependent task cannot run before verified prerequisite |
| FR04 | Execute direct, sequential, parallel and bounded iterative strategies | Representative workflow tests pass |
| FR05 | Resolve roles, skills, tools and capabilities on demand | Missing capability is reported, not fabricated |
| FR06 | Run supported Claude/Codex hosts through explicit adapters | Conformance fixtures for launch, events, stop and supported resume |
| FR07 | Isolate workspaces and scope actions | Unauthorized fixture is rejected in enforced mode |
| FR08 | Supervise process lifetime, attempts and budget | Child-process termination and cap/unknown-spend tests |
| FR09 | Validate contracts and gate transitions | Required missing evidence blocks success |
| FR10 | Group approval requests and bind to revision and scope | Stale/ambiguous reply rejected |
| FR11 | Independently run verification and persist results | Failure/skipped/unknown status retained |
| FR12 | Bind evidence and receipts to artifact revision | Changed commit invalidates prior receipt as applicable |
| FR13 | Record normalized events and inspect runs | Trace reconstructs mission transitions |
| FR14 | Recover after crash and reconcile ambiguous external effects | Fault injection tests; no blind repeat |
| FR15 | Retrieve relevant context with provenance and freshness | Context manifest lists sources and revisions |
| FR16 | Support standard skill format and native project instructions | Install/uninstall leaves unrelated config intact |
| FR17 | Support comparative evaluation and export results | Reproducible baseline and augmentation run records |
| FR18 | Provide machine-readable CLI output and stable error codes | Scripted consumers can distinguish outcomes |
| FR19 | Manage governed knowledge promotion and retrieval | Private/project/curated scope respected |
| FR20 | Support browser QA through optional adapter | Repeatable user-flow evidence tied to tested revision |

## 7. Nonfunctional requirements and invariants

Security: least privilege, default deny for sensitive operations in managed mode, explicit capability boundaries; no self-granted authority, silent contract rewriting or unauthorized access across missions. Worktrees do not constitute OS isolation. Fail closed when mandatory policy cannot be enforced. Read-only reviewer source access can coexist with separate writable test directories. Logs and context must avoid exposing secrets.

Reliability: durable transitions, stable IDs, bounded retries, reconciliation, no claims of exactly-once semantics. No success without mandatory criteria. Cancellation and pause have distinct semantics; an unsupported host pause must become stop/checkpoint rather than pretending to suspend safely. Preserve incomplete runs and reasons.

Performance: bounded concurrency, budgets, on-demand context, deduplication, avoid unnecessary panels; baseline latency and resource measurements before setting numeric SLOs. Spend can be unknown or delayed; do not advertise exact caps if host reporting cannot enforce them.

Portability: Go + Bash core, minimal dependencies; Unix/Linux first is a candidate, other OS support requires explicit verification. Host compatibility matrix includes installed, available, used, observed and enforced; do not claim equivalence across hosts.

Maintainability: modular monolith, typed contracts, versioned schemas, small auditable scripts, clear interfaces, native standards. No new microservices without measured need.

Observability: structured events with IDs, timestamps, run/attempt, outcome and relevant metadata; passive telemetry degradation must not bypass security or evidence gates. Privacy, retention and redaction policies required.

Human usability: readable CLI, predictable status, fewer redundant questions, grouped decisions, no hidden changes in project scope. Machine usability: stable JSON outputs, errors, exit codes and explicit artifacts.

## Business rules and exceptional behavior

| ID | Rule | Related FR |
|---|---|---|
| BR01 | A model cannot grant itself authority or rewrite an approved assignment. | FR07, FR09, FR10 |
| BR02 | Required verification must be satisfied for the exact artifact revision; unknown is not pass. | FR09, FR11, FR12 |
| BR03 | An uncertain external effect must be reconciled before repetition. | FR02, FR14 |
| BR04 | Parallel work requires explicit dependencies and scoped ownership. | FR03, FR04, FR07 |
| BR05 | Unsupported or advisory controls must not be reported as enforced. | FR05, FR06, FR07 |
| BR06 | Promotion of knowledge respects scope and provenance. | FR15, FR19 |
| BR07 | Publication and production operations require separate authority. | FR07, FR10, FR12 |

Constraints: Go and pure Bash for first-party executable code; external hosts and optional tools may use other runtimes. Local-first; Claude Code and Codex initial hosts. No mandatory remote control plane. Assumptions requiring tests: host event completeness, actual isolation, spend reporting, durable recovery and context benefit.

## 15. POC and evaluation plan

Use case: implement and verify one feature on an existing Git repository. Use a disposable fixture repository with known tests and no production credentials. Compare with direct execution under matched model/version, task, initial revision and budget.

- [ ] Create mission with goal and explicit acceptance criteria.
- [ ] Select supported Claude Code or Codex host.
- [ ] Create scoped isolated workspace and record base revision.
- [ ] Execute implementer and capture outputs/events.
- [ ] Run independent tests and independent reviewer where required.
- [ ] Remediate blockers within bounded attempts; preserve failures.
- [ ] Generate revision-bound receipt and present for human approval.
- [ ] Interrupt mid-run and recover without blindly repeating effects.
- [ ] Demonstrate enforced rejection of a prohibited operation.
- [ ] Demonstrate missing evidence prevents success.
- [ ] Run baseline and compare success, regressions, interactions, cost and time.

Initial tests: fake host for deterministic lifecycle, real host smoke, process-group cleanup, stale approval, dependency blocking, budget/unknown spend, contract failure, crash windows, artifact mutation invalidation, workspace isolation. Expand to skills, panels, context/TOON, graph retrieval, coordination and security ablations after baseline. All results remain pending.

## Requirements-to-verification matrix

| Requirements | Proposed verification | Increment |
|---|---|---|
| FR01, FR02, FR03, FR04 | Mission creation, dependency rejection, bounded loops, lifecycle | B, C, E |
| FR05, FR06, FR16, FR18 | Host/skill conformance, ownership ledger, machine output | A, B |
| FR07, FR08, FR10 | Scope denial, termination, budget uncertainty, stale approval | B, C, D |
| FR09, FR11, FR12 | Missing/skipped evidence, independent checks, mutated artifact | B, D |
| FR13, FR14 | Event replay, crash windows, ambiguous effect reconciliation | C |
| FR15, FR19 | Provenance, access boundary, freshness, retrieval experiment | F |
| FR20 | Browser flow and exact-revision evidence | G |
| FR17 | Matched baseline, repeated trials, honest limitations | B, H |

All rows are unverified. Increment definitions are in Software Architecture. Record version, environment, command, expected/actual results and evidence path for each check.

