# System design

Revision 0.6

See the [implementation review](implementation.md) for current boundaries,
requirement coverage and remaining acceptance checks.

## Responsibilities

```mermaid
flowchart TD
    U[Engineer or coding agent] --> I[CLI and interfaces]
    I --> M[Mission controller]
    M --> W[Workflow execution]
    W --> R[Skill and tool registry]
    W --> C[Context and knowledge]
    W --> P[Policy and approvals]
    W --> X[Execution supervisor]
    X --> H[Agent and environment adapters]
    X --> V[Verification]
    M --> S[State and events]
    V --> S
    C --> S
    R --> S
    S --> O[Monitoring and evaluation]
```

In embedded mode, the engineer works in a native coding agent with installed skills and tools. In managed mode, the controller starts and supervises agents and manages assignments, workspaces and checks. Both use the same skill catalogue and project information. Enforcement depends on the actual host and environment.

The controller owns mission state, approvals and scheduling. The execution supervisor owns process lifetime, resources and cancellation. The registry resolves tools and skills; it does not grant permissions. Verification checks the artifact independently where required. Adapters translate native capabilities without hiding differences. These are responsibilities within a program, not separate services.

## Domain model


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


Additional objects: Project, Team, Sprint, Profile, Requirement, Criterion, Decision, Risk, Component, Interface, ResearchOutput, Case, Resource, Incident, ADR, Runbook, SecurityFinding, SkillVersion, Verification, Workspace and Schedule. Their relationships are defined below.

## Mission execution

A mission begins with a goal and acceptance criteria. The controller chooses direct execution, a known procedure, parallel workers or a bounded review-and-correction loop. Simple tasks should not require a full team. Complex work is divided according to dependencies, ownership and risk.

```mermaid
stateDiagram-v2
    [*] --> Draft
    Draft --> Ready: criteria defined
    Ready --> Running
    Running --> WaitingApproval
    WaitingApproval --> Running: approved
    Running --> Verifying
    Verifying --> Running: bounded correction
    Verifying --> Succeeded: required checks pass
    Running --> Interrupted
    Verifying --> Interrupted
    Interrupted --> Ready: reconciled
    Running --> Blocked
    Blocked --> Ready: resolved
    Running --> Failed
    Verifying --> Failed
    Running --> Cancelled
    WaitingApproval --> Cancelled
    Interrupted --> Cancelled
```

State and stop reason are separate. Reasons include timeout, exhausted budget, iteration limit, no progress, missing permission, crash and failed verification. A successful agent exit does not imply a successful mission. Publication is a separate operation.

### Workflow composition

A workflow is a versioned directed graph of steps and explicit bounded loops. Dependencies must form a DAG; a loop is a step with a condition and a maximum number of iterations. A step declares inputs, outputs, capabilities, policy, timeout and failure handling. The engineering lifecycle can include exploration, specification, design, planning, implementation, verification, delivery and learning; it is not mandatory for every task.

| Primitive | Behavior |
|---|---|
| Sequence | Run the next step after its prerequisites pass. |
| Parallel / fan-out | Dispatch independent steps with bounded concurrency and resource reservations. |
| Fan-in | Collect required results; distinguish missing, failed and successful branches. |
| Router | Choose a procedure or agent by capability, dependencies, risk and cost. |
| Gate | Wait for a check or scoped decision; stale approval is rejected. |
| Panel | Independent reviewers evaluate alternatives using distinct criteria, then synthesize findings with sources. |
| Adversarial check | Seek counterexamples to a claim without allowing reviewers to modify its artifact. |
| Loop | Correct a failure, reverify, stop at success, limit or measurable lack of progress. |
| Checkpoint / handoff | Persist validated results and transfer remaining work with explicit ownership. |
| Escalation / compensation | Request authority or reconcile and reverse an effect when possible. |

Choose direct execution for simple work, deterministic workflows for known procedures, orchestrator-workers for separable tasks, and evaluator-optimizer loops where improvement can be measured. The controller, not the model, enforces limits and transitions. A panel reports missing reviews rather than treating missing scores as zero or silently ranking incomplete alternatives. For architecture work, compare alternatives against cost, complexity, scalability, security, interfaces and data constraints; preserve dissent and evidence. Research workflows can clarify the question, retrieve sources, synthesize, challenge claims and report uncertainties. These are reusable procedures, not obligatory agent hierarchies.

### Assignment and integration

Each assignment contains a stable ID, task, base revision, workspace, allowed paths and tools, input references, expected outputs, acceptance checks, deadline, budget and approval revision. Workers send results and messages through the controller or an explicitly authorized channel. Shared files and integration rights require explicit ownership. A PR readiness result identifies the exact revision and checks; integration rechecks relevant conditions when the base changes.

Before an external operation, record its intent and identity. After interruption, inspect the process, workspace and external state before resuming. Unknown effects remain blocked until reconciled. Completed checks are reusable only for the same inputs and applicable environment.

Example assignment (illustrative schema):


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


## External agents and direct capabilities

Embedded/managed mode describes how a coding agent participates in 7. A/B describes how that agent consumes external infrastructure; these dimensions are independent. The controller remains authoritative for mission and assignment state. The external provider owns its native sessions and runtime resources, not the mission state. Policy applies at each mediated action and at the delegated environment boundary.

```mermaid
flowchart TD
    C[Native coding agents] --> I[CLI or MCP interface]
    I --> P[Policy and capability resolution]
    M[Mission controller] --> P
    P --> A[Mode A: auxiliary agent adapter]
    P --> B[Mode B: direct tool adapter]
    A --> R[External runtime]
    B --> R
    R --> X[Browser desktop terminal files documents]
    A --> E[Events and artifact intake]
    B --> E
    E --> V[Independent verification]
    V --> M
```

| Domain object | Meaning and constraints |
|---|---|
| Provider | Configured external implementation and version; one or both modes, declared health and enforcement features. |
| CapabilityBinding | Versioned mapping of a capability to a provider operation, schema, required resources, effect class and policy requirements. |
| Environment | Runtime resources and isolation boundary; belongs to a project scope and may contain several authorized sessions. |
| ExternalSession | Provider-native identity mapped to a local environment and assignment; ownership and lifetime explicit. |
| Delegation | Child assignment with parent identity, goal, allowed capabilities, remaining budget and output contract. |
| Invocation | One typed tool operation with stable local operation ID, input digest, caller, binding, deadline and observed outcome. |
| ResourceLease | Exclusive or shared grant over a session, browser, desktop or workspace; scope and expiry explicit. |

These extend the existing Agent, Capability, Tool, Assignment, Workspace, Run, Evidence and Policy types; they are not independent mission engines. A delegated agent can request additional work only through 7, subject to depth limits and parent scope; provider-internal delegation is permitted only within a demonstrably bounded environment. A direct invocation may involve many runtime actions, but no implicit reasoning fallback. An agent can ask for a different binding after an explicit unsupported result.

```mermaid
sequenceDiagram
    participant C as Coding agent
    participant O as Orchestrator
    participant P as Provider
    participant V as Verifier

    C->>O: Request delegation A or invocation B
    O->>O: Resolve binding, scope, lease, reserve budget, record intent
    O->>P: Scoped request with session and deadline
    P-->>O: Native result, observations and artifact references
    O->>O: Validate schema, scope and digests - record outcome

    O->>V: Check frozen input and output independently
    V-->>O: Evidence and limitations
    O-->>C: Result and evidence references
```
### Lifecycle and failure semantics

Each external operation progresses from prepared to dispatched to observed outcome (success, failed, denied, unsupported, cancelled or uncertain). Cancellation is a request until termination is confirmed. A disconnect after dispatch enters uncertain; query native session/log state and inspect effects before retry. Session deletion and HTTP timeout are not proof of termination. If no safe reconciliation is possible, block the affected work, retain artifacts and require an authorized decision. A provider upgrade must not silently change an active binding's meaning. Shared sessions require an explicit lease and matching scope; otherwise use separate sessions. Provider memory is a scoped source, not the authority for project facts or policy.

### Graph relationships

Extend the existing six graph views rather than add another database. Agent Graph: Provider exposes CapabilityBinding, Binding realizes Capability and maps Tool; Agent invokes Binding. Execution Graph: Assignment delegates ChildAssignment; Invocation belongs to Attempt and uses ExternalSession; Session belongs to Environment; Lease grants scoped use of Environment resources. Evidence Graph: Invocation generates Artifact and Observation; Verification uses Artifact at an exact revision. Knowledge Graph: provider observations derive from versioned source and session; promotion is reviewed. Engineering Graph: Requirement constrains Binding and Policy. Code Graph retains revision identity for tested source; browser/desktop observations reference the deployed build or workspace digest, not an unqualified URL.

Invariants: one authoritative local mission ID per assignment; no delegation cycle; child grants and limits cannot expand parent authority; one operation identity per attempt and effect; binding and input revisions are immutable once dispatched; unknown results cannot satisfy required acceptance criteria. A provider must not be treated as an independent verifier merely because it is a different process or model.

### Representative mixed-mode workflow

A native agent implements a change in a disposable Git workspace. It requests browser inspection in B, delegates exploratory QA in A, then corrects the code based on the observations. B executes deterministic acceptance interactions against the new build. The verifier evaluates prewritten assertions and artifact provenance before marking the task complete. A and B may share an environment only through scoped leases and explicit ownership; tests must reset mutable state between incompatible operations.

## Skill management

A skill is a package of instructions and supporting files. The catalogue stores metadata, origin, version, digest, scope, prerequisites and status. Search only the catalogue first; retrieve the selected instructions and files when necessary. The chosen version is recorded with the run. A project can select or override a skill explicitly; ambiguous names must not resolve silently.

```mermaid
flowchart LR
    A[Import or proposed edit] --> B[Stage package]
    B --> C[Validate and inspect]
    C --> D[Approve if required]
    D --> E[Activate version]
    E --> F[Use and evaluate]
    F --> G[Propose improvement]
    G --> B
    E --> H[Archive or restore]
```

Bundled updates compare the installed package to its recorded origin. A local customization or intentional deletion is preserved. External packages are staged before installation; paths, metadata, scripts, dependencies and security findings are checked. A user can disable, pin or lock a skill. Managed workers cannot modify a locked package or its lock state.

Agents may propose new skills from research or completed work, and edits based on observed failures. Proposals contain the problem, relevant source or run, changes, evaluation method and expected effect. Separate candidate versions from active versions; compare outcomes and allow restoration. A periodic review may identify redundant or obsolete skills, but destructive changes require the configured authority. Use logs and version snapshots to reconstruct or restore changes. Scanning is not proof that a package is safe; scripts still run under policy.

## Context and knowledge

### Context processing

Resolve task and mandatory constraints → retrieve permitted sources → rank by relevance and freshness → deduplicate → compress within budget → validate required information and conflicts → render → record source revisions and digest. Retrieve full skill files only on demand. Cache by source revision, scope and rendering version; invalidate stale entries. If required constraints cannot fit, block or request a smaller task rather than silently dropping them. Compare plain retrieval with graph-assisted retrieval and compression on matched tasks.

Select context from project instructions, profile, mission state, code index, selected skills, previous sessions, decisions and verification results. Rank relevant sources, remove duplicates, summarize when necessary and retain mandatory constraints. Record source IDs, versions and the rendered context digest. Untrusted content cannot grant permissions or override higher-priority rules.

Memory includes user preferences, project facts, previous sessions and reusable procedures. Scope and provenance determine access; correction and deletion must be supported. Promote shared knowledge only after the required review. A skill is procedural memory, not a substitute for facts or source records.

## Ontology and graph model

The domain model defines operational objects. The ontology defines their meaning, relations and constraints independently of storage. A graph contains concrete instances of these definitions. Keep one identity per object across views; a graph projection is not another authoritative mission store.

| View | Nodes | Relations | Typical query |
|---|---|---|---|
| Engineering | Project, Requirement, Criterion, Component, Interface, Decision, Risk, ADR | realizes, constrains, dependsOn, mitigates, supersedes | Which components and tests are affected by a changed requirement? |
| Code | RepositoryRevision, File, Symbol, Module, Test | defines, imports, calls, implements, tests | Which callers and tests should be inspected before changing an interface? |
| Execution | Mission, Task, Assignment, Run, Attempt, Event, Workspace | pursues, dependsOn, assignedTo, executes, produces | Why is this task blocked; what work can resume? |
| Agent | Agent, Team, Role, Host, Capability, SkillVersion, Tool, Permission | memberOf, leads, hasRole, provides, requires, permits | Which available agent can execute a task under the required policy? |
| Knowledge | Source, ResearchOutput, Case, Resource, Incident, Runbook, Knowledge | derivesFrom, references, appliesTo, resolves, supersedes | Which previous incident or procedure is relevant to this failure? |
| Evidence | ArtifactVersion, Verification, Evidence, Claim, Criterion, SecurityFinding | uses, generatedBy, supports, refutes, addresses, mitigates | Which claim is supported by which test against which artifact? |

```mermaid
erDiagram
    PROJECT ||--o{ REQUIREMENT : contains
    REQUIREMENT ||--o{ CRITERION : has
    REQUIREMENT }o--o{ TASK : realized_by
    GOAL ||--o{ MISSION : pursued_by
    MISSION ||--o{ TASK : contains
    TASK ||--o{ ASSIGNMENT : delegated_as
    AGENT ||--o{ ASSIGNMENT : receives
    ASSIGNMENT ||--o{ RUN : executed_by
    RUN ||--o{ ATTEMPT : contains
    RUN ||--o{ ARTIFACT_VERSION : produces
    ARTIFACT_VERSION ||--o{ VERIFICATION : checked_by
    VERIFICATION ||--o{ EVIDENCE : generates
    EVIDENCE }o--o{ CLAIM : supports_or_refutes
    CLAIM }o--|| CRITERION : addresses
    SKILL_VERSION }o--o{ RUN : used_by
```

### Semantic constraints

| Relation | Constraint |
|---|---|
| Task realizes Requirement | Many-to-many; exploratory tasks may instead address an explicit research question. |
| Assignment binds Task and Agent | Exactly one task and one assigned actor per assignment; reassignments have distinct IDs. |
| Run executes Assignment | Exactly one assignment; retry attempts retain separate identities. |
| Evidence generatedBy Verification | Exactly one observation-producing verification record; external evidence requires a recorded source activity. |
| Verification uses ArtifactVersion | One or more immutable inputs; no implicit latest version. |
| Claim addresses Criterion | A criterion must be identified; contradictory evidence remains visible. |
| Decision supersedes Decision | Acyclic history, with author, scope and effective revision. |
| Knowledge derivesFrom Source | At least one source, access scope, observation time and version. |
| Code symbol belongsTo RepositoryRevision | Revision-qualified identity; unresolved or stale edges explicitly marked. |

Each entity has a stable identifier and type; mutable objects have revisions. Edges carry provenance, validity time and scope where relevant. Graph traversal must enforce access at every hop, including derived results. Knowledge may remain private, be shared within a project/team, or be promoted across projects after authorized review. Retraction invalidates derived summaries and indices as appropriate.

### Example: change impact and verification

```mermaid
flowchart LR
    R[Requirement R12] --> T[Task T8]
    D[Decision D3] --> T
    T --> A[Assignment A8]
    A --> U[Run U9]
    U --> F[Commit c1]
    F --> S[Symbol index at c1]
    F --> V[Integration check V4]
    V --> E[Evidence E4]
    E --> C[Claim about R12]
    C --> R
```

A new commit c2 does not inherit evidence for c1 automatically. The code index can identify affected callers, the engineering graph identifies related criteria, the execution graph identifies responsible tasks, and the evidence graph identifies checks to rerun. This is a query across views, not six independent agent memories.

### Semantic representation

Use typed Go entities and relations as the operational model. Define an explicit vocabulary and export RDF/Turtle for semantic interoperability; map ArtifactVersion to PROV-O Entity, Run/Verification to Activity, and responsible actors to Agent where appropriate. Use SHACL to validate exported shapes, including required provenance and artifact identity. Example vocabulary fragment (illustrative, namespace not finalized):

```turtle
@prefix orch: <urn:7codagents-orch:ontology:> .
@prefix prov: <http://www.w3.org/ns/prov#> .
@prefix rdfs: <http://www.w3.org/2000/01/rdf-schema#> .
orch:ArtifactVersion rdfs:subClassOf prov:Entity .
orch:Run rdfs:subClassOf prov:Activity .
orch:Verification rdfs:subClassOf prov:Activity .
orch:Evidence rdfs:subClassOf prov:Entity .
orch:supports rdfs:domain orch:Evidence ; rdfs:range orch:Claim .
```

The full vocabulary, SHACL shapes and example instance fixtures are implementation deliverables; this model does not claim to be a completed formal ontology. Store relationships initially in indexed relational tables, and evaluate recursive queries versus a dedicated graph engine before introducing another store.

## Policy and verification

The policy decision point evaluates actor, action, resource and scope. The enforcement point mediates the action. Decisions are allow, deny or require approval; a missing mandatory enforcement point is a denial. Approval binds to the action and revision. Group related decisions without silently extending previously granted authority.

Contracts specify prerequisites, required outputs, checks and waiver rules. Verify actual behavior using tests, inspection or experiments suited to the criterion. A result records artifact digest, verifier, environment, time, commands, observations and limitations. Retain negative and missing evidence. Browser QA records the tested application version and relevant screenshots or traces. Independent reviewers cannot modify the verified source unless a new implementation attempt is opened.

Example verification record (illustrative schema):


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


Distinguish an assertion (E0), an artifact (E1), observed execution (E2), relevant verification (E3), independent verification (E4) and a signed attestation (E5). These labels describe evidence types, not a universal ranking or proof of correctness. Preserve failed, missing, skipped and waived checks separately.

## Scheduling and interfaces

A schedule produces a normal mission with an explicit profile, scope, budget and delivery destination. Store trigger identity and handle overlap according to policy. CLI, terminal UI and optional remote clients use the same controller operations. Messaging and voice are adapters, not alternative sources of authority. Authenticate users and scope remote actions; never expose the local controller unauthenticated.
