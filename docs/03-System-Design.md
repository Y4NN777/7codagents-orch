# 7software-agent-orch — System Design

**ETF baseline · Revision 0.3 · 2026-12-13**

ETF Design. Logical responsibilities, interactions, domain semantics and guarantees. Technology-specific implementation belongs in [Software Architecture](04-Software-Architecture.md).

## 5. Candidate domain model

| Concept | Meaning |
|---|---|
| Intent | Human expression of a need |
| Goal | Desired result with acceptance criteria |
| Mission | Governed unit of work pursuing goals |
| Task | Bounded unit of work with dependencies and output contract |
| Workflow | Versioned composition of tasks, branching, checks and transitions |
| Agent | Runtime actor capable of reasoning and action |
| Role | Engineering responsibility, not necessarily a distinct agent |
| Capability | Declared functional ability with requirements and outputs |
| Skill | Portable procedural instructions and resources |
| Tool | Concrete executable operation or external interface |
| Host | Agent runtime providing supported interfaces and controls |
| Assignment | Binding of task, agent, workspace, scope and constraints |
| Policy | Rules governing actions and transitions |
| Contract | Verifiable obligations and output schemas |
| Gate | Decision controlling a transition |
| Approval | Human authority bound to scope and revision |
| Run / Attempt | Execution instance / retry instance with durable identity |
| Artifact | Versioned output, input or result |
| Claim | Assertion about an artifact or outcome |
| Evidence | Observation supporting or refuting a claim |
| Event | Recorded state transition or execution observation |
| Knowledge | Governed reusable fact, decision, reference or experience |

```mermaid
flowchart TD
    I[Intent] --> G[Goal and acceptance criteria]
    G --> M[Mission]
    M --> T[Task]
    W[Workflow] --> T
    C[Capability] --> T
    R[Role] --> A[Agent]
    T --> X[Assignment]
    A --> X
    P[Policy and contract] --> X
    X --> U[Run and attempts]
    U --> F[Artifact revision]
    F --> V[Verification run]
    V --> E[Evidence]
    E --> CL[Claim]
    CL --> G
```

Formal ontology work remains open: define classes, typed relations, cardinality, constraints, identity, time, versions, provenance and access boundaries. Maintain Engineering, Code, Execution, Agent, Knowledge and Evidence views without requiring separate stores. Map provenance to PROV-O where useful; evaluate SHACL and RDF export. Operational Go types are not a substitute for semantic definitions.

## 8. Logical architecture

```mermaid
flowchart TD
    H[Human / agent interfaces: CLI, skills, optional MCP/TUI] --> O[Go orchestration core]
    subgraph Core
      O --> M[Mission and workflow engine]
      M --> C[Capability registry and router]
      M --> CT[Context compiler]
      M --> P[Policy and contract gates]
    end
    M --> X[Execution supervisor]
    P --> X
    X --> A[Host adapters]
    X --> B[Bash / Git / tool adapters]
    X --> V[Verification and evidence]
    M --> S[Durable mission state and event journal]
    X --> S
    CT --> K[Knowledge and artifacts]
    V --> K
    S --> E[Observability and evaluation]
    A --> CC[Claude Code / Codex / future hosts]
```

Modules are logical responsibilities, not separately deployed services. Go owns state, scheduling, lifecycle, typed policy decisions, contracts, budget accounting, verification aggregation, CLI and events. Bash owns installation, bootstrap, preflights, hooks, operational scripts and tool wrappers; no untrusted eval or complex policy parser in shell. External tool runtimes can have separate dependencies.

Embedded mode candidate: native host invokes installed skills and hooks that access orchestrator capabilities; controls may be advisory. Managed mode candidate: Go supervises agent sessions and controls tool environment, workspaces and transitions; enforceable guarantees still require verified mediation and isolation. Neither mode should claim unsupported capabilities.

## 9. Execution semantics

Reference engineering lifecycle: Explore → Specify → Design → Plan → Execute → Verify → Deliver → Learn. Phases are conditional; simple tasks bypass unnecessary gates where policy permits. Workflow primitives: sequence, parallel, fan-out/fan-in, routing, gate, review panel, adversarial verification, bounded loop, escalation, checkpoint, handoff, compensation. Avoid general-purpose workflow language before concrete cases justify it.

```mermaid
stateDiagram-v2
    [*] --> Draft
    Draft --> Ready: scope and criteria valid
    Ready --> Running: dispatch
    Running --> WaitingApproval: approval needed
    WaitingApproval --> Running: valid approval
    Running --> Verifying: artifact produced
    Verifying --> Running: bounded remediation
    Verifying --> Succeeded: mandatory criteria satisfied
    Running --> Interrupted: crash or stop
    Interrupted --> Ready: reconciled checkpoint
    Running --> Blocked: policy or dependency
    Blocked --> Ready: constraint resolved
    Running --> Failed: unrecoverable error or exhausted limits
    Verifying --> Failed: limits exhausted
    Running --> Cancelled: cancellation
    WaitingApproval --> Cancelled
    Succeeded --> [*]
    Failed --> [*]
    Cancelled --> [*]
```

Represent state separately from outcome/reason: budget exhausted, iteration limit, stalled, timeout, missing permission, crash, failed tests, uncertain external effect. A run exiting zero is not sufficient for mission success. Delivery may require separate approval; success in the POC means verified artifact ready for human acceptance, not automatic merge.

Adaptive strategy candidate: direct agent for simple tasks; deterministic procedure for known steps; orchestrator-workers for separable dependencies; evaluator-optimizer for measurable improvement. Route by risk, verifiability, dependencies, complexity and budget. Keep default execution sequential unless parallel benefit is justified.

## 10. Work assignment and collaboration contracts

Example (illustrative JSON; not final schema):

```json
{
  "assignment_id": "A-001",
  "mission_id": "M-001",
  "task_id": "T-001",
  "role": "implementer",
  "host": "codex",
  "base_revision": "<full commit SHA>",
  "write_scope": ["internal/example/"],
  "required_outputs": ["patch", "test-report"],
  "max_attempts": 2,
  "timeout_seconds": 900,
  "approval_revision": 1
}
```

Add task dependency IDs, workspace identity, permission profile, budget reservation, immutable context manifest, expected verification and escalation conditions. Separate workspace ownership from repository merge authority. Example feature: API contract unlocks frontend and backend; integration verifies combined revisions before readiness. Workers deliver READY receipts; only authorized human or controller can integrate. Do not build merge trains initially.

## 11. Policy, contracts and evidence

Decision point receives principal, action, resource and contextual constraints; enforcement point mediates actual operations. Allow, deny or require approval. Audit each sensitive decision. Do not use model output as authority. Use native sandbox capabilities and OS isolation when necessary; test escapes and unsupported hosts. Hooks and regex detectors are useful defense in depth, not complete isolation.

Contracts declare prerequisites, output schemas, required checks, evidence references, waiver policy and applicability. Distinguish contract satisfied from not loaded, unknown, unmet, missing and waived. A waived required check cannot silently count as passed. Verify exact artifact versions; approval is scoped to content/revision and cannot be carried to materially different decisions.

Evidence example:

```json
{
  "schema_version": 1,
  "mission_id": "M-001",
  "task_id": "T-001",
  "artifact": {"type": "git_commit", "sha": "<full SHA>"},
  "verification": {"run_id": "V-001", "type": "integration_test", "status": "passed", "exit_code": 0},
  "claims": [{"requirement": "REQ-001", "status": "verified", "evidence": "EV-001"}]
}
```

Actual schema must include verifier identity, time, environment and input/output digests or references, failed/skipped checks, provenance and relevant version. E0 claim, E1 artifact, E2 execution, E3 relevant verification, E4 independence, E5 signed attestation are candidate labels, not a universal assurance scale. A signed false claim is still false.

## 12. Context, persistence and observability

Context compiler inputs: engineer profile, project knowledge, mission state, code graph, skills/standards and previous evidence. Resolve → retrieve → rank → deduplicate → compress → validate → render → track. Required constraints never dropped. JSON/JSONL for state and events, Markdown for instructions, optional TOON for model-facing structured data, TOML candidate for human config, RDF/Turtle candidate for ontology exchange.

SQLite candidate for state; append-only event journal and artifact store; checkpoint only after recording validated result. External side effects use intent record, operation identity and reconciliation; ambiguous effect blocks or requests human review. Test crash windows and schema migrations. Store only necessary context and redact secrets. Optional passive TUI and OpenTelemetry export; no broker required.

### 17.8 Ontology and graph engineering baseline

Use stable typed IDs, explicit relations and provenance. Define the operational schema first while maintaining semantic definitions from day one. Candidate relations: Goal hasCriterion Criterion; Mission pursues Goal; Task realizes Requirement; Assignment binds Task and Agent; Run executes Assignment; Artifact generatedBy Run; Verification uses Artifact; Evidence generatedBy Verification; Evidence supports/refutes Claim; Claim addresses Criterion; Decision constrains Task; Knowledge derivedFrom Source. Every evidence relation references a specific artifact version; every approval references a scope digest and revision. Distinguish absence of evidence from negative evidence. Map Artifact to PROV Entity, Run to Activity, responsible human/agent to Agent, where semantics match. RDF/Turtle projection and SHACL constraints are later implementation steps, not grounds to discard the ontology. Code graph adapters should preserve repository revision and index freshness. No graph server required until retrieval experiments justify it.

## Design rationale and alternatives

| Decision | Alternative | Rationale / limitation |
|---|---|---|
| Adaptive direct/workflow execution | Mandatory team on every task | Avoid unnecessary coordination; routing benefit must be measured |
| Independent verification | Producer self-certification | Reduces conflict of interest, but reviewer agreement is not proof |
| Local durable state | Remote workflow control plane | Lower operational burden; recovery guarantees require fault injection |
| Native host adapters | Universal lowest-common-denominator interface | Preserve host capabilities; report unsupported controls explicitly |
| Typed model with semantic projections | Mandatory RDF database in runtime | Keep execution simple while retaining ontology; evaluate projection and retrieval |
| Scoped assignments | Shared mutable workspace | Reduce conflicts; worktrees alone do not enforce security |

Deployment and enforcement choices remain subject to engineering ADRs.

