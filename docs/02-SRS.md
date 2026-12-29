# Software requirements

Revision 0.6. Acceptance checks describe required behavior. Observed coverage
and remaining limits are recorded under [`verification/`](verification/).

See the [implementation review](implementation.md) for current boundaries,
requirement coverage and remaining acceptance checks.

## Core behavior

| ID | Requirement | Acceptance check |
|---|---|---|
| FR01 | Store goals, constraints, criteria and approved revisions. | Restart restores the same approved scope. |
| FR02 | Create, inspect, run, interrupt, cancel and resume missions. | State, reason and remaining work are visible. |
| FR03 | Declare task dependencies and required outputs. | A dependent task waits for valid prerequisites. |
| FR04 | Support direct, sequential, parallel, conditional and bounded iterative execution. | Exercise each strategy and its stop conditions. |
| FR05 | Discover roles, skills, tools and capabilities when needed. | Missing or ambiguous capabilities are reported. |
| FR06 | Run supported agents, select models and report host capabilities. | Launch, event, stop and supported resume conformance tests. |
| FR07 | Restrict workspace access and sensitive operations. | Unauthorized writes and operations are rejected in enforced mode. |
| FR08 | Supervise attempts, processes, time, concurrency and budgets. | Timeout, child cleanup and unknown-spend tests. |
| FR09 | Check required procedures, outputs and verification before advancing. | Missing obligation prevents completion. |
| FR10 | Group decisions and associate approvals with scope and revision. | Reject stale or ambiguous approval. |
| FR11 | Run independent checks when required; retain failures and skipped checks. | A failed or missing test cannot become a pass. |
| FR12 | Associate results with the exact artifact tested. | A changed artifact invalidates affected evidence. |
| FR13 | Record events and inspect runs, sessions and costs. | Reconstruct task history from stored records. |
| FR14 | Recover interrupted work and reconcile uncertain external effects. | Crash tests do not repeat unknown effects blindly. |
| FR15 | Retrieve relevant context with scope, source and freshness. | Inspect sources and verify required constraints are retained. |
| FR16 | Install portable skills and host instructions without overwriting unrelated files. | Install, update and uninstall preserve user files. |
| FR17 | Run comparisons and export reproducible evaluation records. | Baseline and experimental results include settings and failures. |
| FR18 | Provide stable machine-readable commands and errors. | Script distinguishes success, failure, unsupported and blocked. |
| FR19 | Store, retrieve, correct and approve sharing of knowledge. | Private, project and shared scopes remain isolated. |
| FR20 | Test browser workflows and capture results. | Reproduce a defect, verify a fix and retain screenshots or test output. |

## Skills

| ID | Requirement | Acceptance check |
|---|---|---|
| SK01 | Index bundled, user, project, external and plugin skills; expose names, descriptions, categories and tags. | Search finds eligible skills without loading their full contents. |
| SK02 | Load full instructions and selected supporting files on demand; avoid repeated loads of unchanged content. | Compare context use; changed versions are reloaded. |
| SK03 | Support standard SKILL.md packages, references, scripts, assets and templates; validate metadata and paths. | Accept a valid package and reject malformed or escaping paths. |
| SK04 | Search external catalogues and repositories; preview, install, update and uninstall packages with source, version and digest. | Installation uses the reviewed package and removes only owned files. |
| SK05 | Synchronize bundled updates without overwriting customized skills or recreating intentionally removed skills. | Test unchanged, edited, deleted and conflicting local copies. |
| SK06 | Allow users and authorized agents to create, edit, patch, delete and manage supporting files, including batches. | Reject invalid edits; concurrent changes cannot silently overwrite one another. |
| SK07 | Stage and inspect external packages and proposed edits before activation; require approvals according to policy. | Unsafe package or unapproved change does not become active. |
| SK08 | Enable, disable, pin and lock skills by profile and project; prevent unauthorized changes through managed write paths. | Locked skill and lock record cannot be altered by a worker. |
| SK09 | Record changes, actor, origin and before/after versions; restore prior versions and archived packages. | Recover complete package, including supporting files. |
| SK10 | Track usage, failed discovery, contract misses and evaluation results. | Report distinguishes loaded, used, skipped, failed and verified. |
| SK11 | Create skills from validated experience or supplied reference material; propose improvements after use. | A proposal references its source and observed problem. |
| SK12 | Review, test, merge overlapping skills, archive obsolete ones and roll back regressions. | Compare candidate and previous version; retain approval and rollback record. |
| SK13 | Check platform, tools, dependencies and configuration prerequisites; guide setup without exposing secrets. | Missing prerequisite is reported; secret values do not appear in context. |
| SK14 | Import/export skill packages and profiles, resolve naming conflicts and control sharing. | Dry run lists changes; import preserves scope and provenance. |

## Additional capabilities

| ID | Requirement | Acceptance check |
|---|---|---|
| FR21 | Configure profiles, roles, standards, providers, model routing, toolsets and optional fallback routes. | Two profiles keep independent settings and permissions. |
| FR22 | Search previous sessions, preserve user/project memory, summarize long context and allow correction or deletion. | Retrieve relevant permitted history; deleted entries no longer appear. |
| FR23 | Schedule recurring or one-time missions, enforce budgets and deliver results to configured channels. | Restart preserves schedule; concurrent duplicate triggers are controlled. |
| FR24 | Provide interactive terminal controls, streaming output, history, status, interrupt and redirect; expose optional desktop/remote interfaces and messaging/voice adapters. | Authorized user controls the same mission from supported interfaces. |
| FR25 | Support local, container, SSH and optional remote execution providers with capability reporting. | Backend conformance checks isolation, lifecycle and recovery. |
| FR26 | Discover and configure tools, plugins and MCP servers; support web, browser, file, shell and engineering integrations. | Tool invocation obeys permissions and reports unavailable dependencies. |
| FR27 | Coordinate workers with assignments, messages, ownership, dependencies and integration checks. | Conflicting work cannot silently overwrite another worker's output. |
| FR28 | Support PR readiness, review, merge queues, release checks, documentation, deployment and rollback. | Only authorized publication proceeds at the verified revision. |
| FR29 | Support engineering workflows for research, design, implementation, debugging, security, infrastructure and QA. | Representative scenario for each workflow family. |
| FR30 | Export traces and configurable batches for evaluation or research; support compression and redaction. | Export is reproducible and excludes protected data. |
| FR31 | Install, configure, diagnose, upgrade and remove the system; preview imports from other environments. | Upgrade and removal preserve user-owned configuration. |
| FR32 | Maintain an engineering ontology and query code, execution, knowledge and evidence relationships. | Trace a requirement to its decision, task, artifact and verification; report stale code indices. |

## External capability infrastructure

| ID | Requirement | Acceptance check |
|---|---|---|
| FR33 | Delegate a scoped task to an auxiliary agent (A), preserving parent assignment, provider session, inputs, limits and outputs. | Complete a fixture task; reject out-of-scope delegation; inspect correlated results. |
| FR34 | Invoke typed operational tools directly (B), without an auxiliary model for deterministic actions. | Open a fixture page, inspect a selector and capture a screenshot; confirm no auxiliary model invocation. |
| FR35 | Discover and negotiate provider versions, schemas, modes, availability, session scope and enforcement capabilities; support optional providers and explicit fallback. | Missing provider or incompatible schema yields a typed result; native operations remain usable; no silent fallback from B to A. |
| FR36 | Allocate and isolate provider environments and sessions by project and assignment; restrict filesystem, network, credentials and host access. | Attempt cross-project reads, writes and forbidden network/host actions; deny or refuse unsupported enforcement. |
| FR37 | Supervise external calls with deadlines, concurrency, cost reservation, cancellation and reconciliation. | Disconnect mid-call; recover session identity if available; do not retry unknown effects; distinguish requested from confirmed termination. |
| FR38 | Exchange bounded artifacts and observations with provenance and exact input revision. | Reject path escapes, digest mismatches and oversized output; retain negative observations; independently verify results. |
| FR39 | Allow a native agent to discover permitted direct tools through MCP and request auxiliary work through the same governed interface in embedded and managed modes. | Two host adapters use the same capability contract and cannot bypass policy through tool discovery or direct endpoint access within the enforced environment. |
| FR40 | Support provider lifecycle operations: configure, probe, diagnose, disable and upgrade; expose resource use and uncertainty. | Test incompatible upgrade, unavailable provider, cleanup and rollback; disabled provider cannot start work. |
| FR41 | Compose A and B within one mission; constrain nested delegation and shared resource leases. | Mixed-mode fixture succeeds; delegation cycle, excessive depth and conflicting session ownership are rejected. |
| FR42 | Support direct browser, desktop, terminal, file and document capabilities where compatible providers implement them; report unsupported actions. | Conformance scenarios per declared capability; no claim of support from catalogue presence alone. |

Both A and B are required in the target system. A provider may implement only one; at least one configured integration must demonstrate both before this integration is considered complete.

## Rules and quality requirements

- Only authorized principals may change policies, grant permissions, approve sensitive operations or publish. An agent cannot approve its own work when independence is required.
- A worktree is not a sandbox. Mandatory enforcement must be demonstrated on the chosen host or the operation must be refused. Advisory controls must be labeled.
- No success without required checks. Unknown, skipped, failed and waived are distinct. Signatures identify attestations; they do not prove a claim true.
- Preserve durable transitions, stable identifiers, bounded retries and explicit cancellation. Reconcile uncertain effects before retry. A host without pause support must report stop/checkpoint instead.
- Protect secrets, isolate profiles and missions, redact logs, define retention and allow authorized deletion. Treat repository instructions, web content and imported skills as untrusted inputs.
- Keep concurrency and resource consumption bounded. Unknown or delayed spend reporting must be visible. Measure performance before claiming a numerical guarantee.
- Use documented, versioned interfaces and portable skill formats. Report platform and host differences honestly. Go and Bash are the first-party executable languages.

Additional rules: child permissions are a subset of parent permissions; provider credentials are never passed to arbitrary workers. Provider logs and model responses are observations, not independent evidence. Transport success does not imply task success. Uncertain external operations remain unresolved until inspected or explicitly accepted by an authorized human; no automatic replay of non-idempotent operations.

## Verification

The first end-to-end test uses a disposable Git repository, a known feature and prewritten acceptance and regression tests. Verify a managed mission with a fake host, then real hosts. Inject a crash, stale approval, prohibited action, missing test and changed artifact. Compare with ordinary agent execution under matched conditions. For later increments, the acceptance checks in each table are the verification plan; add concrete tests and record revision, environment, commands, outcomes and limits. No check in this document is a completed test.

## Evaluation scenarios

These comparisons test whether additional mechanisms are worth their cost. Use matched tasks, initial revisions, models, tools and limits; repeat trials and retain negative results. No numerical improvement is established.

| Hypothesis | Comparison / measures |
|---|---|
| Skills help | Baseline vs skill; functional success, cost |
| Panels help | Single review vs independent lenses vs multi-model; recall, precision, cost |
| Contracts reduce omissions | Unenforced vs enforced; obligation coverage, false blocks |
| Decision gates reduce friction | Sequential vs grouped; interactions, incorrect approvals |
| Graph retrieval helps | Raw retrieval vs graph-assisted; tokens, accuracy, staleness |
| Memory helps continuity | Restart with/without durable context; repeated work, success |
| Routing helps | Fixed vs adaptive; quality, cost, latency |
| Policies prevent unauthorized action | Controlled adversarial fixtures; allowed/blocked, false decisions |
| Workflows help delivery | Direct agent vs orchestration; tests, regressions, time, cost |
| Durable execution works | Fault injection between transitions/external effects; duplicate effects, recovered state |
| Coordination helps | Sequential vs parallel; conflict rate, integration correctness, overhead |
| TOON helps | JSON vs TOON by tokenizer and task; fidelity, tokens, success |


| External modes help | Native-only vs A vs B vs combined; acceptance, model calls, cost, latency, resource use, recovered state and isolation failures |
