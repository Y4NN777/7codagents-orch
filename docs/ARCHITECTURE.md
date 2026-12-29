# Software architecture

Revision 0.6 — implementation plan, not a description of completed software.

See the [implementation review](implementation.md) for current boundaries,
requirement coverage and remaining acceptance checks.

## Implementation choices

Use a modular Go application, Bash scripts, Git CLI and SQLite for local state. Go handles structured data, scheduling, policy, process supervision, verification and interfaces. Bash handles installation, environment setup, hooks and small operational procedures. Prefer standard-library components; introduce dependencies after checking their benefit and maintenance cost.

Use JSON for contracts and machine output, JSONL for exported events, Markdown for instructions, and a documented human-readable configuration format. Evaluate TOON for model-facing structured context, not as a replacement for protocol JSON. Support Agent Skills, AGENTS.md, MCP and ACP where applicable. Evaluate RDF/Turtle, PROV-O and SHACL for semantic exchange and validation, and OpenTelemetry for trace export. External protocol and library support must be checked against installed versions.

Start on Linux with local execution and Claude Code/Codex adapters. Validate container and SSH backends next; other execution providers, platforms and interfaces require conformance tests. SQLite uses modernc.org/sqlite v1.35.0 in P0.2 (ADR-001); sandbox implementation, browser bridge, graph index and terminal UI libraries remain engineering choices. Compare candidates with small tests before adding them.

## Technology stack

The following is the implementation baseline and candidate list. A candidate is not an installed dependency. Select exact versions and verify licensing, supported platforms and maintenance before adoption.

| Area | Baseline / candidate | Decision or check |
|---|---|---|
| Core | Go standard library, context, os/exec, sync, net/http, text/template | Selected; structured logic and lifecycle in Go. |
| Scripts | Bash, Git CLI; ShellCheck and Bats for checks | Selected languages and Git; verify portability. |
| CLI | Standard flag or Cobra | Choose after implementing representative subcommands and JSON output. |
| Concurrency | Goroutines, context, errgroup | Bound workers; test cancellation and goroutine cleanup. |
| Database | SQLite; modernc.org/sqlite v1.35.0 | Selected in P0.2; crash durability remains to be tested. |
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
    Probe() Capabilities
    Start(spec LaunchSpec) (RunHandle, <-chan Event, error)
    Resume(spec ResumeSpec) (RunHandle, <-chan Event, error)
    Stop(handle RunHandle) error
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

This is the current `internal/host` contract; later fields such as policy profile, budget reservation and stream handles are added when their consumer exists. LaunchSpec carries mission/assignment/workspace, a deadline, optional controller-assigned durable `RunID`/`Attempt`, and either an argv vector (never interpolated through a shell) for command hosts or a prompt for native hosts. Native adapters require a non-zero future deadline and a verified isolation boundary, failing closed with `ErrIsolationUnavailable`; ResumeSpec carries controller identity, workspace, prompt, a valid native session ID and deadline, and never turns a malformed or unknown resume request into a fresh launch. Start returns a handle and an event stream that yields `run.started`, normalized observations (unknown native records preserved opaquely) and exactly one final `run.terminated` before closing; sequence numbers and delivery order agree, and a consumer that stops draining must not block supervision or Stop. Payloads pass a digest-by-default size policy before delivery, and delivery bounds memory/spool retention while counting dropped observations. The terminal payload carries a canonical `outcome`; native hosts may also report a semantic `result` state separate from OS exit. Probe returns per-feature support and enforcement level; unsupported controls return typed errors rather than silent fallbacks, and unverified CLI behavior is reported as advisory rather than enforced. Stop validates handle identity, requests termination and returns once the run has ended, never proving absence of external effects. No provider-specific types leak into mission logic.


## External infrastructure integration (A and B)

Decision: integrate Agent Zero as the initial optional external provider, not as the core orchestrator or a mandatory runtime. Use its distributed image as an external dependency; no Python source enters the first-party Go/Bash core. The provider is a real integration dependency, not a reference architecture to imitate. Alternative providers must implement the same observable contracts. [7orchbridge](https://github.com/Y4NN777/7orchbridge/blob/305dd9d24e20214219eb2855377e2f917f76a16f/docs/ARCHITECTURE.md) owns the image lifecycle, native plugin, private API and Go SDK. The provider adapter here will use that SDK. Mission policy, grants, budget, worker-facing MCP and independent verification remain here. Workers receive neither Docker access nor upstream credentials.

The following upstream interfaces guide bridge development. The process fixture only tests the orchestration contract. Integration requires a mixed mission using authenticated delegation (A) and a direct operation with model transport disabled (B), with evidence verified by this repository.

### Transport and implementation choices

| Surface | Observed upstream interface | Use in 7 |
|---|---|---|
| Mode A | HTTP `POST /api_message`, `X-API-KEY`; `context_id`, `message`, `project_name`, `agent_profile`, `lifetime_hours`, attachments; returns context and response | 7orchbridge HTTP adapter; task delegation with bounded input and durable context mapping. |
| Logs/files | `GET/POST /api_log_get`, `POST /api_files_get` | Inspect results and collect approved artifacts; verify exact schemas against pinned source. |
| Termination | `POST /api_terminate_chat` removes chat context and persisted chat | Not a confirmed process-stop contract; collect evidence before cleanup; test provider/runtime cancellation. |
| Native MCP | `send_message`, `finish_chat` in helpers/mcp_server.py | Alternative A transport, not direct browser/desktop tools; keep raw endpoint behind policy. |
| A2A / ACP | Agent communication / editor connector | Optional A interoperability after conformance; not direct capability transport. |
| Mode B | Internal browser runtime, desktop session manager and execution tools | Thin versioned bridge to selected runtime operations; no model loop; validate external API stability, authentication and cancellation. |
| 7-facing MCP | MCP Go SDK candidate | Expose governed delegation and direct tools to Claude Code/Codex; do not give workers raw upstream API credentials. |

Upstream inspected: repository `agent0ai/agent-zero`, tree/ref `a6e41ca5330af21371f15fc62798f09f0393eedb` from the repository inspection; validate actual release and image digest before deployment. Source paths: `api/api_message.py`, `api/api_terminate_chat.py`, `helpers/mcp_server.py`, `plugins/_browser/tools/browser.py`, `plugins/_desktop/api/desktop_session.py`, `docs/developer/connectivity.md`, `LICENSE`. The repository licence is MIT; review bundled dependencies and notices before redistribution. No upstream code copied in this design revision.

### Ports and schemas

```go
// Proposed ports; use the existing Host port for agent execution where semantics match.
type ExternalProvider interface {
    Probe(ctx context.Context) (ProviderManifest, error)
}
type DelegationProvider interface {
    Delegate(ctx context.Context, req DelegationRequest) (ExternalResult, error)
    Inspect(ctx context.Context, ref ExternalRef) (ExternalStatus, error)
    Cancel(ctx context.Context, ref ExternalRef) (CancellationResult, error)
}
type CapabilityProvider interface {
    Invoke(ctx context.Context, req InvocationRequest) (ExternalResult, error)
    Inspect(ctx context.Context, ref ExternalRef) (ExternalStatus, error)
    Cancel(ctx context.Context, ref ExternalRef) (CancellationResult, error)
}
```

The domain owns typed requests and policy; provider-specific mapping stays in adapters. An ExternalRef contains local operation ID, provider instance, native session/operation ID if known, environment and attempt. A timeout before obtaining a native session ID remains uncertain if dispatch may have occurred. A ProviderManifest advertises modes, version, tools, JSON schemas, effect class, resource needs and supported enforcement, lifecycle and cancellation semantics. The gateway validates schema and authorization before every dispatch and stores a canonical input digest; it does not accept arbitrary provider commands as a capability description.

Example proposed direct invocation (not an upstream endpoint):

```json
{
  "schema_version": "1",
  "operation_id": "OP-001",
  "assignment_id": "A-001",
  "mode": "direct",
  "binding": "browser.inspect@1",
  "environment_id": "ENV-001",
  "session_id": "S-001",
  "input": {"selector": "#greeting"},
  "deadline_ms": 10000
}
```

Return normalized outcome, native reference, observed effects, usage or unknown usage, artifact digests and diagnostic information. Distinguish transport failure from provider failure and verification failure. A delegated request additionally carries goal, acceptance criteria, scope and budget; a direct request has a typed operation and no natural-language subagent prompt. Do not expose a generic unrestricted shell or browser evaluate endpoint by default. Bind the caller identity server-side rather than trusting a model-supplied assignment ID.

### Bridge alternatives and deployment

For B, first probe a supported direct runtime API. If insufficient, test a small separately deployed upstream extension exposing typed actions through a private HTTP/MCP endpoint; if it requires Python, treat it as an external adapter with its own packaging and licence, not first-party core. Alternatively connect directly to the same browser infrastructure through CDP or a dedicated browser MCP server, where supported, while retaining the provider for A. This avoids coupling to private Python objects. Compare session sharing, artifact access, version stability, isolation, cancellation, no-LLM execution and maintenance cost. Do not select a bridge merely because an internal method exists. A browser-only substitute is not completion of the target desktop/terminal/document capability family.

Deploy a pinned image in a private container network or loopback-only local service; separate instances for mutually untrusted projects/assignments until stronger isolation is proven. Mount only approved workspace or staged input/output directories, enforce resource limits and network rules externally, avoid privileged containers, host socket and broad host mounts. Keep API tokens in secret storage accessible only to the gateway. Explicitly authorize host connector access; no ambient host credentials. Direct tools and delegated tasks share the same environment policy; a delegated model's internal actions cannot be assumed mediated by 7. If mandatory restrictions cannot be enforced, refuse the delegation. Preserve provider version and configuration digest, and test cleanup of browser, desktop, child processes and files. A local native-only install does not need this service.

### Persistence extension

Extend existing operations/attempts tables with provider instance, binding version, external session reference, environment, parent assignment, dispatch state, deadline and reconciliation result when a real consumer needs them. Store provider manifests, session ownership and leases transactionally; correlate events with mission/task/run/attempt/operation. Record intent before network I/O and outcome after observation. No distributed transaction with provider; inspect ambiguous effects instead of promising exactly once. Stage retrieved files into a bounded intake directory, validate paths, lengths and digests, store immutable artifact references and redact logs. Keep provider history for evidence according to retention policy before deleting native chats.

### Implementation and verification slices

- Preserve the integrated P0.3 workspace, supervision and recovery boundary. Run external-provider integration spikes in isolated environments; do not rewrite the existing mission engine.
- A: fake HTTP server tests for success, malformed response, timeout, unknown session and unavailable provider; real isolated task, retrieval and independent assertion; prove stop behavior or report unsupported.
- B: one direct browser fixture through the bridge, inspect DOM and capture screenshot without an auxiliary model invocation; test invalid schema, denied destinations, session ownership, interruption and restart. Instrument model calls and resource usage rather than infer from API success.
- Both: one mixed A/B mission from a native host through the governed interface; verify exact deployed build revision, artifact digests, stale evidence, budget/depth limits, unavailable provider, cross-project access and unknown external effects. Compare native-only/A/B/combined under matched limits.
- Expand desktop, terminal, files and documents only after capability-specific conformance. Verify upgrade and cleanup. Record decisions and actual results in existing verification and AI-provenance records; no integration is declared implemented by this document.

These slices implement FR33–42 and contribute to FR05–08, FR11–14, FR20, FR25–27 and FR32. The initial A and B spikes may proceed independently, but the combined acceptance is required. Neither replaces the other.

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

P0.3 implements the trusted local fixture path through `mission run`.
SQLite schema 3 stored attempt history, including workspace, argv, process
identity and observed outcome, with integrity constraints and at most one
active attempt per mission; schema v4 adds host/native-session and host-event
identity for idempotent observations. Beginning and finishing a run commit the
attempt, journal entry and mission transition together; later observations use
optimistic revisions. Reconciliation checks a recorded `boot_id:starttime`
identity and refuses a live process, requires `--force` for unknown liveness,
and never replays the worker. Workspaces and stream logs are retained for
inspection. See ADR-023/024/028 and the P0.3/P0.4 verification records for the
observed scope and limits. This process backend is not a native coding-agent
adapter or an enforced sandbox.

P0.4 adds native adapters behind the Host port: `internal/host/claude` and
`internal/host/codex` run fixed non-interactive CLI argv with the prompt on
stdin, normalize JSONL/stream-json records, preserve unknown records opaquely,
drain oversized lines, and supervise process groups with SIGTERM then SIGKILL.
They require a non-zero future deadline and a verified bubblewrap-style
boundary through `internal/host/isolation`; the boundary probe uses a minimal
credential-free environment and failures are fail-closed. Handles and
`run.started` carry PID and `/proc` process identity. A default payload policy
digests free-form content recursively and caps payload size (raw is explicit,
bounded opt-in); event delivery uses a bounded queue plus an unlinked spool and
counts drops in the terminal event. Schema v4 stores host/native-session and
host-event identity and makes observations idempotent; `mission run --host
fake` exercises the controller-owned lifecycle with deterministic fake
observations. `ResumeSpec` requires controller identity and native session ID;
Claude and Codex implement stub-tested resume (reported advisory), while fake
remains unsupported; malformed specs are refused, never silently launched
fresh. `internal/host/hosttest` holds the shared conformance suite (including
stalled-consumer and resume cases); adapter tests use deterministic stubs and
boundary stubs, and CLI tests inject deterministic hosts. Native adapters are
still not called automatically by `mission run` (only an explicit
`--native-opt-in` path with prompt, deadline and a verified boundary exists).
Real `bwrap` filesystem-write confinement was validated in a disposable VM;
host `bwrap` still fails (`setting up uid map: Permission denied`) and fails
closed. The opt-in `mission run --host local --isolate` path wraps a local
worker in the same probed filesystem boundary and records the wrapped argv;
it is filesystem-write confinement only, leaves the host root readable and
does not isolate the network. Authorized live smoke attempts in that VM failed
before a successful turn (expired Claude login; Codex usage limit and a
read-only `CODEX_HOME` requirement). Codex launches now copy a configured
state source into a fresh mode-0700 disposable state directory outside the
workspace, bind it writable into the same boundary as `HOME`/`CODEX_HOME` and
remove it after the run or failed start; symlinks and special files are
skipped and copies are bounded, the source is untouched and state is not kept
across runs. A free `--check` live preflight verifies probe, boundary and
adapter state readiness without a provider call, and the opt-in
`scripts/verify-isolation.sh` reproducibly checks local `--isolate` behavior
where `bwrap` works (including in the VM; host `bwrap` still fails closed).
The [Codex smoke](verification/P0.4-codex-live.md) validated one opt-in
in-memory rollout handoff across two disposable homes. See ADR-025–033 and the P0.4 verification records.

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
| 6 | Compose full engineering workflows, browser tests and external tools, including both external modes. | FR20, FR21, FR26, FR29, FR33–42 |
| 7 | Schedule and supervise work across configured environments and interfaces. | FR23–25 |

These are useful increments, not mandatory phase gates. Start evaluation and security checks in increment 1. Where a later feature is essential to an earlier increment, implement the necessary subset then. Do not declare later requirements dropped because the first slice is small.

## First implementation slice

Continue from the existing P0.1 CLI/fake host and P0.2 SQLite mission store. P0.3 added workspace preparation, supervision and recovery. P0.4 now has the hardened streamed Host port, payload/delivery limits, schema v4 durable host observations, fake-host mission wiring, fail-closed isolation/deadline handling, stub-tested Claude Code and Codex adapters with resume conformance, and a gated live smoke harness/template. Follow-up commits add isolation probe details, an explicit non-default `--native-opt-in` native mission path and opt-in `--host local --isolate` wrapping; all require the probed boundary. Real bubblewrap enforcement and the local isolate path were validated in a disposable VM, while owner-authorized live smoke attempts failed before a successful turn. A later Codex adapter smoke passed. Follow-up code adds a disposable per-run writable Codex home (source copied outside the workspace, bounded, removed after the run; not persisted), enforces proxy allowlisting and adapter state preflight in the live harness, adds a free `--check` mode and an opt-in `scripts/verify-isolation.sh` reproducible boundary check. [Claude launch and resume](verification/P0.4-claude-live.md) also passed with a disposable writable profile. Keep native execution opt-in. Create a disposable repository with prewritten acceptance tests. Execute a mission, supervise the worker, run independent checks, produce a revision-bound readiness record and stop for approval. Test interruption, stale approvals, process cleanup, prohibited operations, missing evidence and changed artifacts. Only claim the guarantees that pass.

Compare with direct agent execution using the same task, starting revision, model, tools and limits. Record all attempts, costs where available, time, human interventions and functional results. Repeat across tasks before generalizing. Skill evaluations should also compare a candidate against no skill and the previous version where relevant.

Record the rationale for SQLite driver/durability, isolation, host contracts, workflow representation, graph projection, skill storage and licensing decisions when they become consequential. Verify dependencies and preserve required attribution if code is incorporated. No tests have been executed as part of this design revision.

### Local verification and approval (first P0.5 slice)

For trusted local and fake attempts, the controller selects the latest
completed attempt at the requested Verifying revision. It runs each
pre-pinned check in a separate snapshot outside the database lock.
Before recording verification.completed, it checks the mission revision
and journal cursor again. The controller reserves the verification event
namespace. The receipt uses the existing v1 contract and SQLite v4 journal.

Only explicit approval of the latest READY receipt can commit Succeeded.
The controller rechecks the scope, run, ordered criteria, current Git HEAD,
dirty flag and working artifact digest. Ordinary transitions cannot grant
success. See [CLI](CLI.md#verify-and-approve-a-trusted-local-fixture) and
[observed limits](verification/P0.5-local.md).

### Native verification profile

Native launch adds the controller's initial revision and content digest to
run.started before invoking the adapter. The journal and attempt determine
which profile can produce or approve a receipt. For Claude Code and Codex,
only the isolated Bash profile is eligible. It inspects the original ref
as data without running Git in the returned repository, and compares the
working files with the recorded baseline. It runs each approved script in
a fresh network namespace with a read-only copy of the artifact. The
worker's configuration cannot select a local fallback. See the
[verification record](verification/P0.5-native.md) for the tested boundary.
