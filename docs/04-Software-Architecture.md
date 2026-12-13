# Software architecture

Revision 0.5 — implementation plan, not a description of completed software.

## Implementation choices

Use a modular Go application, Bash scripts, Git CLI and SQLite for local state. Go handles structured data, scheduling, policy, process supervision, verification and interfaces. Bash handles installation, environment setup, hooks and small operational procedures. Prefer standard-library components; introduce dependencies after checking their benefit and maintenance cost.

Use JSON for contracts and machine output, JSONL for exported events, Markdown for instructions, and a documented human-readable configuration format. Evaluate TOON for model-facing structured context, not as a replacement for protocol JSON. Support Agent Skills, AGENTS.md, MCP and ACP where applicable. Evaluate RDF/Turtle, PROV-O and SHACL for semantic exchange and validation, and OpenTelemetry for trace export. External protocol and library support must be checked against installed versions.

Start on Linux with local execution and Claude Code/Codex adapters. Validate container and SSH backends next; other execution providers, platforms and interfaces require conformance tests. SQLite driver, sandbox implementation, browser driver, graph index and terminal UI libraries remain engineering choices. Compare candidates with small tests before adding them.

## Technology stack

The following is the implementation baseline and candidate list. A candidate is not an installed dependency. Select exact versions and verify licensing, supported platforms and maintenance before adoption.

| Area | Baseline / candidate | Decision or check |
|---|---|---|
| Core | Go standard library, context, os/exec, sync, net/http, text/template | Selected; structured logic and lifecycle in Go. |
| Scripts | Bash, Git CLI; ShellCheck and Bats for checks | Selected languages and Git; verify portability. |
| CLI | Standard flag or Cobra | Choose after implementing representative subcommands and JSON output. |
| Concurrency | Goroutines, context, errgroup | Bound workers; test cancellation and goroutine cleanup. |
| Database | SQLite; modernc.org/sqlite or mattn/go-sqlite3 | SQLite selected; compare pure Go builds, CGO, locking and crash durability. |
| Contracts | JSON Schema; Go validator candidate | Versioned schema, invalid payload fixtures. |
| Agent hosts | Claude Code, Codex CLI; ACP adapter when supported | Native conformance, session control, capability negotiation. |
| Tools | MCP Go SDK, explicit tool adapters | Version negotiation, permissions, resource and tool handling. |
| Policy | Typed Go first; CEL-Go, Cedar-Go or OPA if needed | Compare expressiveness, determinism and maintenance; do not install all. |
| Isolation | Native host sandbox, Linux Landlock or Bubblewrap; containers | Test actual write/network restrictions and fail-closed behavior. |
| Browser | chromedp or Rod with Chromium/CDP | Reuse controlled sessions; measure startup, resource use and screenshot/trace capture. |
| Code graph | Tree-sitter, LSP, SCIP | Compare symbol resolution, cross-language support and incremental indexing. |
| Graph storage | SQLite adjacency tables first; dedicated graph store only if justified | Query latency, access checks and index freshness. |
| Ontology | RDF/Turtle, PROV-O, SHACL | Semantic exchange and shape validation; select Go tooling or external validator after spike. |
| Context | Markdown, JSON, optional TOON | Measure token cost and fidelity; preserve machine-readable canonical data. |
| Search | SQLite FTS5; optional vector retrieval | Compare lexical, semantic and graph retrieval; check deletion and provenance. |
| Configuration | TOML candidate, YAML frontmatter for skills | Human-readable, explicit precedence and validation. |
| Observability | JSONL export, OpenTelemetry GenAI conventions | Redaction, trace correlation, overhead and failure isolation. |
| Terminal UI | Bubble Tea candidate | Add only after interactive use cases need it. |
| Attestations | in-toto statements, SLSA provenance where applicable | Verify schema and signatures; no claim of correctness solely from signing. |
| Durable workflows | Local transactional controller; Temporal, Restate, DBOS Go or Watermill alternatives | Compare only if local design cannot satisfy demonstrated requirements. |
| Testing | Go testing, race detector, fuzzing, ShellCheck, Bats, disposable repos | Test behavior, concurrency, crashes and hostile inputs. |

No mandatory Node.js, Python or Bun runtime for first-party code. External hosts and integrations may have their own dependencies. No required Redis, Kafka, Kubernetes or graph server in the first implementation.

## Code boundaries

```text
cmd/orch/       entry point
internal/       application and domain code; adapters and storage as needed
skills/         built-in skill packages
workflows/      reusable procedures
scripts/        Bash setup and operational scripts
tests/          fixtures and integration tests
docs/           requirements and design
```

Do not create empty packages for future features. Domain code must not import host-specific or storage implementations. Compose concrete implementations at the entry point. Use interfaces at actual boundaries; the following are required operations, not fixed Go signatures.

| Boundary | Operations |
|---|---|
| Host | Probe capabilities, start, resume, stop, stream events, report session identity. |
| Execution backend | Prepare workspace, launch process, restrict environment, cancel, reconcile and clean up. |
| Store | Load state, commit transition and events atomically, reserve resources, query history. |
| Policy | Decide action; identify required enforcement and approval. |
| Skill registry | Search, resolve version, read files, stage, validate, activate, restore and inspect history. |
| Verifier | Execute checks against immutable inputs and return observations. |
| Context | Resolve sources, render context and record provenance. |
| Interface adapter | Authenticate and translate commands, stream results, deliver notifications. |

### Go interfaces


```go
// Concrete types live in the domain; adapter packages implement these ports.
type Host interface {
    Probe(ctx context.Context) (HostCapabilities, error)
    Start(ctx context.Context, spec LaunchSpec) (RunHandle, error)
    Resume(ctx context.Context, spec ResumeSpec) (RunHandle, error)
    Stop(ctx context.Context, handle RunHandle) error
}
type Policy interface {
    Decide(ctx context.Context, req ActionRequest) (PolicyDecision, error)
}
type Verifier interface {
    Verify(ctx context.Context, spec VerificationSpec) (VerificationResult, error)
}
type Store interface {
    LoadMission(ctx context.Context, id string) (Mission, error)
    // Atomically update state and append events with optimistic revision check.
    Commit(ctx context.Context, transition Transition) error
}
```

LaunchSpec contains argv (not interpolated shell), workspace ID, immutable assignment/context references, policy profile, deadline, budget reservation, allowed environment keys and host version. RunHandle carries run/attempt IDs, native session identity where available, process identity and stream handles. Probe returns per-feature support and enforcement level; unsupported Resume must return a typed error. Supervisor owns stream draining and termination. A context cancellation requests process termination; it does not prove termination. Verify must bind results to exact inputs and verifier identity. No provider-specific types leak into mission logic.


## Persistence and recovery

Use transactional tables for missions, tasks, dependencies, assignments, runs, attempts, events, approvals, operations, budgets, artifacts, evidence, context manifests, schedules, profiles and skill metadata. Use foreign keys, stable IDs, uniqueness constraints and optimistic revision checks. A state transition and its event are committed together. Export JSONL from committed events rather than maintaining two independent authoritative journals.

### Logical storage schema


| Table | Primary identity / key fields |
|---|---|
| missions | mission_id, revision, goal, state, reason, created_at |
| tasks | task_id, mission_id, contract_digest, state |
| dependencies | task_id, prerequisite_id, required_output |
| assignments | assignment_id, task_id, host, scope, workspace_id, policy_digest |
| attempts | run_id, attempt_no, native_session_id, process_identity, state, deadline |
| events | event_id, mission_id, sequence, type, payload, occurred_at |
| approvals | approval_id, gate_id, revision, subject_digest, principal, decision, expiry |
| operations | operation_id, intent_digest, state, observed_effect, reconciliation_status |
| artifacts | artifact_id, digest, git_revision, location, producer_run |
| evidence | evidence_id, artifact_id, criterion_id, verifier_run, status, input_digest |
| budgets | reservation_id, run_id, reserved, observed, unit, uncertainty |
| context_manifests | manifest_id, digest, scope, sources, rendering_version |


Additional tables: skill_versions, skill_origins, skill_edits, skill_locks, skill_tombstones, profiles, schedules, knowledge_sources, graph_nodes, graph_edges and index_revisions. Use scoped identity and immutable revision references.

Store large outputs and skill versions as files with content digests. Stage files before committing references; detect missing or corrupted content. Store skill origin manifests, local overrides, deletion markers, lock status and an edit journal. Serialize competing edits and use revision checks. Keep complete package snapshots for rollback. Retention and cleanup must not delete referenced versions or active run data. Test migrations, backup and restore.

For each run: validate dependencies and policy, reserve resources, record launch intent, start process with stable attempt identity, capture session identity and streams, record termination, freeze artifact, verify and commit outcome. Use process-group cleanup and verified process identity, not PID alone. A controller ownership lock prevents simultaneous schedulers from dispatching the same work. Reconcile expired leases against real process state before takeover. External effects need operation IDs and reconciliation; no exactly-once guarantee is assumed.

### Execution sequence

```mermaid
sequenceDiagram
    participant C as Controller
    participant S as Store
    participant H as Host supervisor
    participant V as Verifier
    C->>S: Commit assignment, reservation and launch intent
    C->>H: Start attempt
    H-->>C: Process identity and events
    C->>S: Persist state and events
    H-->>C: Exit and artifact
    C->>V: Verify frozen artifact
    V-->>C: Results and evidence
    C->>S: Commit outcome and receipt
    Note over C,S: Reconcile incomplete effects before retry
```

## Safety

Launch workers with explicit arguments, a minimal environment, scoped credentials and restricted filesystem/network access where required. Use native host sandbox or OS containment and test negative cases. Worktrees coordinate source changes but do not isolate processes. Run repository tests and skill scripts as untrusted code. Protect active skill versions and policy files outside worker write roots; a command parser alone cannot enforce this boundary.

Validate archive paths, symlinks, package sizes and metadata; stage imported skills without executing their scripts. Compare reviewed and installed digests. For updates, use atomic replacement, version checks and rollback. Do not copy secrets into skill files, logs or context. Bash uses quoted arguments and cleanup traps; never evaluate model-generated shell strings as configuration. Do not bypass host safety controls.

## Interfaces and events

CLI commands should support human output and versioned JSON output. Initial groups: `init`, `doctor`, `status`, `config`, `host`, `profile`, `agent`, `skill`, `mission`, `workflow`, `evidence`, `knowledge`, `schedule`, `eval` and `watch`. Skill operations include list/search/show, install/update/uninstall, create/edit/patch, enable/disable, pin/lock, history/restore/archive and evaluate. Names are provisional until the interfaces are exercised.

Separate command exit status from mission status. Distinguish invalid usage, failed operations, blocked or approval-required operations, unsupported features and uncertain state. Events carry schema version, ID, source, mission/task/run/attempt, sequence, timestamp, type and payload. Include lifecycle, tool, skill, policy, approval, verification, artifact, knowledge, budget and recovery events. Unknown native events remain opaque. Redact sensitive content and apply retention. Monitoring failure must not bypass mandatory checks.

Use local IPC only when needed for detached missions or interactive clients. Remote interfaces and scheduled execution can share the same controller through authenticated adapters. Do not introduce a broker or distributed control plane before a concrete use requires one.

## Implementation order

| Increment | Observable result | Requirements |
|---|---|---|
| 1 | Run one scoped feature mission in a fixture repository and verify its result; interrupt and recover it. | FR01–14, FR18 |
| 2 | Use and manage portable skills from native agents; install, edit, update, lock and restore without losing user changes. | FR05, FR16, FR31, SK01–09, SK13–14 |
| 3 | Coordinate parallel assignments and safely integrate verified changes. | FR27–28 |
| 4 | Retrieve project context, prior sessions and graph information with provenance. | FR15, FR19, FR22, FR32 |
| 5 | Learn and evaluate skills; compare candidate versions and record improvements. | SK10–12, FR17, FR30 |
| 6 | Compose full engineering workflows, browser tests and external tools. | FR20, FR21, FR26, FR29 |
| 7 | Schedule and supervise work across configured environments and interfaces. | FR23–25 |

These are useful increments, not mandatory phase gates. Start evaluation and security checks in increment 1. Where a later feature is essential to an earlier increment, implement the necessary subset then. Do not declare later requirements dropped because the first slice is small.

## First implementation slice

Build a minimal CLI and state store with a fake host, then connect one real host and the second through the same boundary. Create a disposable repository with prewritten acceptance tests. Execute a mission, supervise the worker, run independent checks, produce a revision-bound readiness record and stop for approval. Test interruption, stale approvals, process cleanup, prohibited operations, missing evidence and changed artifacts. Only claim the guarantees that pass.

Compare with direct agent execution using the same task, starting revision, model, tools and limits. Record all attempts, costs where available, time, human interventions and functional results. Repeat across tasks before generalizing. Skill evaluations should also compare a candidate against no skill and the previous version where relevant.

Record the rationale for SQLite driver/durability, isolation, host contracts, workflow representation, graph projection, skill storage and licensing decisions when they become consequential. Verify dependencies and preserve required attribution if code is incorporated. No tests have been executed as part of this design revision.
