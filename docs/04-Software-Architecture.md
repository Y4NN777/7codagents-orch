# 7software-agent-orch — Software Architecture

**ETF baseline · Revision 0.3 · 2026-12-13**

ETF Design and Build/Verify handoff. Implementation baseline, not executed software. Go ports and schema examples are illustrative until compiled and tested. Start with a vertical slice rather than empty package scaffolding.

## 13. CLI candidate

```bash
orch init
orch doctor
orch status
orch host list
orch host install claude
orch host install codex
orch agent list
orch capability search
orch skill list
orch mission create
orch mission run
orch mission pause
orch mission resume
orch workflow validate
orch workflow run
orch evidence verify
orch knowledge search
orch eval run
orch watch
```

Command names illustrative. Stable JSON output, meaningful errors, dry run for installation where applicable, explicit approvals and no unsolicited overwrites. Managed vs embedded capability matrix must verify skills, instructions, hooks, subagents, MCP, transcripts, resume and enforcement separately. Installation ledger should track ownership and preserve user edits.

## 14. Candidate technology and repository structure

P0: Go, Bash, Git CLI, SQLite (driver TBD), JSON/JSONL/Markdown, JSON Schema, direct Claude/Codex adapters, Go tests. P1: ACP/MCP, CEL-Go if justified, browser via chromedp/Rod, Bubble Tea, OpenTelemetry. P2: formal RDF/SHACL projection and advanced graph storage. See investigation for alternatives, not dependencies selected by default.

```text
cmd/orch/
internal/              # grow only as needed
  mission/ workflow/ agent/ capability/ host/
  policy/ contract/ execution/ context/
  knowledge/ evidence/ evaluation/ events/
agents/ skills/ workflows/ policies/ contracts/
ontology/ hooks/ scripts/ adapters/ profiles/
evals/ tests/ docs/
```

This is a responsibility map, not an instruction to scaffold empty packages. Prefer a small vertical slice before broad modularization.

## 16. Technical decisions and validation register

| Engineering decision | Baseline or validation activity |
|---|---|
| Product boundary | Orchestrator and engineering assurance, not a new coding agent |
| Primary users | Individual engineers first, teams later |
| Operating modes | Managed POC first, embedded interface later |
| Autonomy | Explicit bounded delegation and human-sensitive gates |
| Initial host | One real host first, then second via conformance interface |
| Storage | Local transactional SQLite with durable artifacts |
| Policy | Typed minimal policy first; actual Linux isolation verified |
| Workflows | Small typed primitives, no new DSL initially |
| Knowledge | Provenance-aware context manifest first, richer ontology after domain review |
| Evaluation | Baseline-first; remove mechanisms without benefit |
| Licensing | Review both upstream licenses and notices before copying; own project license TBD |
| Integration boundaries | 7prompt, YAKACH, Kio optional, define ownership separately |

The product direction is established. The remaining activities are engineering investigations and acceptance tests, not a new product questionnaire. No source code or external repository has been modified by this consolidation.

### 17.1 Component boundaries and dependency direction

| Component | Owns | Does not own |
|---|---|---|
| CLI | Input parsing, machine/human output, explicit user commands | Mission transitions, direct DB mutations |
| Mission service | Goals, revisions, lifecycle, cancellation and approval requests | Host-specific CLI flags |
| Workflow executor | Dependency scheduling, bounded retries, resource leases, strategy execution | Unbounded autonomous planning |
| Registry | Versioned role, capability, skill, workflow and host descriptors | Executing arbitrary installation code |
| Host adapter | Native launch/resume/stop, transcript normalization, capability reporting | Authority to approve or merge |
| Supervisor | Process groups, deadlines, streams, cleanup, spend observation | Functional acceptance |
| Workspace manager | Git base, worktrees, dirty state and artifact identity | OS sandbox guarantees |
| Policy and contract | Action decisions, enforcement requirements, criteria evaluation | Granting authority from model text |
| Evidence service | Receipts, artifact digests, verification results and provenance | Treating model assertions as proof |
| Context service | Source selection, immutable context manifests and scoped retrieval | Silent removal of constraints |
| Store | Atomic transitions, durable event/outbox and metadata | External side effects |
| Evaluation | Matched experiments, metrics and reports | Automatically promoting unreviewed changes |

Dependency rule: domain types and contracts do not import adapters or storage implementations. The CLI composes concrete implementations. Keep these as Go packages only when the vertical slice needs a boundary; no mandatory daemon in P0.

```mermaid
flowchart LR
    CLI --> M[Mission service]
    M --> W[Workflow executor]
    M --> S[Transactional store]
    W --> P[Policy and contracts]
    W --> X[Execution supervisor]
    X --> H[Host adapters]
    X --> G[Git and sandbox]
    W --> V[Verification and evidence]
    V --> S
    W --> C[Context compiler]
    C --> R[Registry and knowledge]
    H --> E[Normalized events]
    E --> S
```

### 17.2 Go ports (illustrative API, not compiled code)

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

### 17.3 State and persistence

SQLite is the initial baseline; driver, durability settings and migration tool are implementation experiments. Proposed logical tables:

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

Use foreign keys, uniqueness constraints and optimistic revision checks. State transition and its event are committed together. Append-only means application-level immutable history, not tamper-proof storage. Export JSONL from committed events; do not dual-write independent authoritative journals. Store large outputs as files with digests, atomically staged before committing references. Missing blobs are integrity errors. Schema migrations and backup/restore must be tested. A single local controller holds a renewable ownership lock; competing writers fail or reconcile, never silently take over a live run.

### 17.4 Execution and recovery protocol

1. Validate mission revision, goal, DAG and capability requirements. Reject cycles in dependencies; bounded loops are explicit workflow constructs, not cyclic task dependencies.
2. Resolve immutable assignment, context manifest, policy and contract; reserve budget and concurrency slot.
3. Record launch intent and stable attempt identity before spawning. Start in scoped workspace; record verified process identity and native session ID when available.
4. Normalize events; preserve raw transcripts subject to redaction and retention. Record output and terminal process status separately from task outcome.
5. Freeze artifact revision, run mandatory independent checks, record failed/skipped/unknown evidence. A dirty tree must be committed or content-addressed explicitly before verification; a SHA alone does not identify dirty content.
6. On verification failure, reroute within allowed scope and bounded retry budget; on no progress, stop with reason. Never retry a sensitive external side effect solely because of timeout.
7. On restart, reconcile process identity, workspace state and outstanding external operations. Unknown effects block replay until resolved. An expired lease does not prove a process died.
8. On verified completion, create READY receipt; publication remains a separately authorized operation. Release reservations and clean up only owned resources; retain evidence.

```mermaid
sequenceDiagram
    participant C as Controller
    participant S as Store
    participant H as Host/Supervisor
    participant V as Verifier
    C->>S: Commit assignment and launch intent
    C->>H: Start bounded attempt
    H-->>C: Process identity and events
    C->>S: Record state and events
    H-->>C: Exit and artifact
    C->>V: Verify frozen revision
    V-->>C: Results and evidence
    C->>S: Atomic outcome and receipt reference
    Note over C,S: Recovery reconciles incomplete operations before retry
```

### 17.5 Normalized event and error contract

Events have schema_version, event_id, mission_id, task_id, run_id, attempt, sequence, timestamp, source, type and payload. Sequence is assigned by the controller/store, not inferred from wall clocks. P0 types: mission.created, mission.transitioned, task.dispatched, run.started, run.output, run.terminated, approval.requested, approval.resolved, policy.decided, verification.completed, artifact.recorded, evidence.recorded, budget.updated, recovery.reconciled. Unknown host events are preserved as opaque records, not interpreted as success.

CLI JSON output uses `{schema_version, ok, result, error}`; stdout is machine output, stderr diagnostic. Proposed exit codes: 0 successful command, 1 operation failed, 2 invalid usage/config, 3 blocked or approval required, 4 unsupported capability, 5 inconsistent/uncertain state. Mission status remains separate from CLI exit status (status query can succeed for a failed mission). Version contracts and conformance fixtures before external release.

### 17.6 Security and trust boundaries

Managed-mode POC: Linux-first candidate. Launch with minimal environment, no production credentials, explicit read/write roots, network restriction where supported, and separate verifier workspace. Git worktrees coordinate changes but are not security isolation. Native host sandbox or OS containment must pass negative tests before declaring an enforced profile. Build/test scripts and repository instructions are untrusted inputs; verifier executes them with a constrained environment. No shell eval of agent-generated text. Bash scripts use quoted arguments, explicit exit handling, temporary files and cleanup traps; Go handles structured parsing, concurrency and authority. No blanket bypass of host safety. Embedded mode reports advisory versus enforced controls individually. Sensitive operation requires revision-bound authorization and an actual enforcement point; missing enforcement blocks the operation.

## Behavioral increments (ETF Build and Verify)

| ID | Observable result | Dependencies / first check |
|---|---|---|
| A | Engineer invokes a portable capability in native host | Minimal installer, fake host; unrelated config preserved |
| B | Goal becomes a scoped, verified READY artifact | Minimal state, one host, Git, contracts and checks; fixture feature |
| C | Interrupted mission resumes safely | B; crash/reconcile and process cleanup |
| D | Policy, approval and evidence govern completion | B; negative tests and changed-revision rejection |
| E | Multiple agents coordinate dependency-aware work | B–D; isolated lanes and integration tests |
| F | Relevant scoped knowledge is retrieved and reused | B; provenance and retrieval benchmark |
| G | Full engineering lifecycle is composable | A–F as applicable; research/design/browser/release scenarios |
| H | Augmentation is measured and improved | Baseline begins with B; repeated matched experiments |

Start with B as the managed-mode POC, including minimum D and C guarantees necessary for safe execution. A can be explored independently. Do not defer security or verification until a later increment when required by the current one.

## Technical dependency sequence (not mandatory approval gates)

| Phase | Deliverable | Exit gate |
|---|---|---|
| P0.1 | Repository bootstrap, Go module, Bash conventions, schemas, fixture repo, fake host | Clean build, deterministic unit tests, documented commands |
| P0.2 | Mission store, transitions, event journal, DAG validation | Restart, stale revision, invalid transition and dependency tests |
| P0.3 | Git workspace, supervisor, cancellation, fake host integration | Process cleanup, crash reconciliation, scope and ownership tests |
| P0.4 | First real Claude or Codex adapter, then second | Real smoke run and host conformance; unsupported features honest |
| P0.5 | Policy, approvals, contracts, independent tests, READY receipt | Negative isolation tests, stale approval and changed artifact rejection |
| P0.6 | End-to-end POC and matched baseline | All POC criteria in 02-SRS.md demonstrated or explicitly failed/blocked |
| P1 | Portable skill installation, context retrieval, browser QA, panels, parallel lanes | Per-capability conformance and measured value |
| P2 | Rich graph projections, governed learning, advanced evaluation, delivery integration | Provenance, retrieval and coordination experiments |

These are technical dependency steps supporting behavioral increments, not independent product deliverables or mandatory ETF gates. P0 can use fake hosts before paid calls and does not require external services. P1/P2 are rollout groups, not exclusions from product scope. Do not invent estimates or declare completion without execution. No automatic push or production operation. Before the first commit, review upstream MIT licenses and NOTICE files; record source versions and attribution.

### 18.1 First vertical slice: concrete acceptance scenario

Fixture repository exposes a small deterministic feature with prewritten acceptance tests and an unrelated regression test. Freeze initial commit, task wording, model/version, available tools and limits. Execute a direct baseline and an orchestrated arm; record all attempts, time, human interactions, available token/cost data, tests and unverified claims. Test the fake host with injected process crash, stale approval, missing receipt and changed artifact. Test the real host only with scoped test credentials if required. An interrupted run is not a success until reconciled. POC acceptance is verified READY, not automatic merge. Compare multiple tasks and repetitions before claiming a general improvement; a single smoke run proves integration only.

### 18.2 Outstanding engineering ADRs (not owner questionnaires)

- ADR-001: SQLite driver and durability profile, chosen by build/portability and crash tests.
- ADR-002: Linux sandbox/enforcement approach, chosen by negative tests and host compatibility.
- ADR-003: Host launch/resume and event normalization, chosen by conformance against installed versions.
- ADR-004: Workflow schema and minimal primitives, chosen by implementing concrete cases.
- ADR-005: Ontology projection and graph retrieval, chosen by semantic validation and retrieval evaluation.
- ADR-006: License and upstream reuse, chosen after source and notice audit; owner approval only if needed for project licensing.

No ADR is considered resolved merely by appearing in this document. Implementation and experiments remain unperformed.

## Verification record and handoff

For every increment record requirement IDs, commit or content digest, test environment, commands, expected and actual outcomes, evidence paths, failed/skipped checks and unresolved limitations. Review changes against the design and revise affected documents when evidence contradicts an assumption. Do not claim implementation or experimental success in advance.

