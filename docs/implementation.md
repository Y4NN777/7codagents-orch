# Implementation review · 29 December 2026

The [requirements](02-SRS.md) and [architecture](ARCHITECTURE.md) describe
the target. This review compares them with the P0 closure, local P1–P7
increments and native experiments through code revision `59760ee`.
The [revision index](verification/revisions.csv) maps historical IDs in
these records to commits with corrected authorship. Both versions have
identical file trees. Use the repository column to select the right project.
The [delivery plan](goals/2026-12-29-p1-p7.md) tracks what to integrate next.
A test of one path establishes only that path. The rows below describe
coverage and a remaining check for each requirement, without a completion score.

## Managed integration follow-up

The [handoff](verification/2026-12-29-handoff.md) summarizes the six workstreams, evidence and remaining acceptance checks.

The tables below extend the audit baseline at `59760ee`. The subsequent
[managed CLI](CLI.md#managed-native-turns) imports continuity, opens a
budgeted SQLite attempt, restores the workspace and adapter session, and
checks prior note access. Current-session eligibility and independent
verification are separate. SQLite now derives format costs from charged
attempts and controller receipts. [Git integration](CLI.md#concurrent-git-integration)
publishes checked disjoint contributions on an isolated reference and
supports a history-preserving rollback. Version 2 connects verified
task outputs to Git blobs. Each task can supply a single file or
a bundle of up to 64 regular files in one sibling commit.
[Explicit edits](CLI.md#deletions-and-executable-modes) bind deletions and
executable changes to the original mode and blob. The [batch test](../internal/cli/batch_test.go)
covers concurrent producers, a dependent consumer, SQLite approval,
preparation, acceptance, stale workspace refusal and rollback. The
[recovery test](../internal/cli/integration_test.go) kills the CLI process
at response write after both apply and rollback. A fresh command recovers
the observed tip each time. A [publication race](../internal/integration/git_test.go)
holds two commands at the final evidence check and verifies exactly
one reference update succeeds. Machine crashes and filesystem loss
remain untested. Native CLI coverage here is
injected-host coverage. The [controller crash test](../internal/cli/recovery_process_test.go)
uses separate real Linux processes for controller and worker and simulated
Claude Code and Codex adapters. It kills the controller before registration
and at the first stream read. In the first case reconciliation confirms
controller death and releases the reservation. In the second it refuses
the live worker, records loss after confirmed exit and retains the
unpriced reservation. The [launch gate test](../internal/host/isolation/gate_test.go)
kills the process that owns the release pipe while the launcher waits.
The target command never writes its marker. The [staged recovery test](../internal/cli/recover_stage_test.go)
exits a controller process on both sides of SQLite settlement, after
writing the protected checkpoint. Both simulated profiles recover exactly
one terminal event and one cost. The CLI refuses changed workspaces and
duplicate recovery. Live providers, machine failures and operations
without terminal evidence need separate qualification.

[Result delivery](CLI.md#result-delivery) now transfers terminal workflow
summaries over mutual TLS to a SQLite inbox. The [loopback check](../tests/delivery-smoke.sh)
covers a recurring schedule, cancellation, receiver restart, duplicate
delivery and grant withdrawal. An external timer can now invoke `workflow tick` without a long-running waiter.
[Schedule allowances](CLI.md#recurring-local-workflows) cover local
concurrent admission and retain uncertain spend. [Worker leases](CLI.md#distributed-workflow-leases) now bind one
attempt to a certificate and contract. [Billing reconciliation](CLI.md#workflow-billing-reconciliation)
accepts a final amount from a trusted local operator. Automated invoice
ingestion and qualification across physical hosts remain open.
[Remote supervision](CLI.md#remote-supervision) adds scoped status and
cancellation to the TLS listener. The [two-container test](../tests/distributed-smoke.sh) uses
separate network namespaces, distinct SQLite files and the same session
name on both sides.

The [MCP service](CLI.md#scoped-mcp-tools) binds discovery and calls to
the mission policy and a finite grant. The SDK client exercises an isolated
stdio relay. Managed tests use bound SQLite attempts for both host types.
[Offline registration](CLI.md#offline-client-registration) passed on Claude
Code 2.1.358 and Codex 0.180.0 with fresh profiles. Claude reported a
connected server and Codex discovered both permitted reference tools.
Model-selected invocation and model-backed delegation remain open.

### Agent Zero discovery boundary

On 29 December 2026 the local [7orchbridge](https://github.com/Y4NN777/7orchbridge)
preview at `3fcf693` verified authenticated discovery in the real Linux
amd64 image `agent0ai/agent-zero@sha256:28a9a19e3168d44d53c78fb1a6c7cf086c9e7d6d621d906660d5ec1170d065c1`.
The runtime reported Git revision `2b0b3a416d80638379dc575798a4174ab4d3e1d9`.
The dedicated container had no external network or published ports.
The same generation and volume passed the private handshake after restart.
The bridge rejected missing and incorrect keys and protocol 2.
Protocol 1, extension 0.1.0, advertised **zero operations**.

Local bridge revision `9ef9307` subsequently qualified the 0.2.0 plugin
on the same image. An authenticated blank AgentContext persisted across
a restart. A different agent, duplicate creation and revoked access were
refused. Offline creation required the verified cl100k vocabulary cache.
The private Unix socket SDK test used a separate bridge process and a
fixed administrator-selected assignment. It exercised no model, browser
or orchestrator provider. This release advertised no operations.

Keep Docker administration and native credentials outside worker scope.
The [optional adapter](CLI.md#agent-zero-browser-capture) at `4acdb4a`
used the local SDK at `bccbd0a` and plugin 0.3.0. A real Agent Zero
browser captured an offline page. The orchestrator checked the JPEG
marker and digest, then recorded a verified SQLite dispatch. At
`b72f586` an isolated MCP client exercised that path in 30.37 seconds,
with a 12,200-byte artifact, changed input denial and replay denial.
The client was a test process using an assignment labelled claude-code.
Neither Claude Code nor Codex was launched. The runtime could not
reach external services and logged blocked embedding resource downloads.
The paired bridge at `c639429` with plugin 0.4.0 also records cooperative
stops. The paired MCP tests verified a 12,186-byte capture in 36.62 seconds
and a separate cancellation scenario in 23.89 seconds including setup.
An isolated MCP client cancelled a dispatched browser call.
A second, trusted client read the matching native acknowledgement.
No JPEG was published and the orchestration reservation remained held.
The bridge separately tested process loss after intent and refused to
redispatch the original operation. This does not establish termination
after a hard crash. Model-backed delegation, arbitrary external navigation,
registration with live hosts and a combined A+B mission remain open.

### Paired MCP qualification on 29 December 2026

The orchestrator archive at `3776ae2` (code `126cebf`) used
[7orchbridge](https://github.com/Y4NN777/7orchbridge) at `8e3ee7d`.
Docker reported network mode `none` and no host port bindings on the
dedicated instance. The image and plugin were unchanged from the
0.4.0 test above. After rebuilding the bridge with `make build`, we
ran its `tests/message-auth.sh` and the [paired MCP helper](CLI.md#agent-zero-browser-capture)
with the inspected generation and the bridge binary.

| Check | Observation |
|---|---|
| Mode A authentication | The empty request returned 401 without credentials and 400 with credentials. No model received a message. |
| Mode B via isolated MCP | `TestNativeMCP` passed in 25.18 seconds. The client verified 12,198 bytes against SHA-256 `0be659a0f7a5c3d61dd119cdf70651804f9da42c9156d36c015243bde930011b` and rejected changed input and replay. |
| Mode B cancellation | `TestNativeMCPCancel` passed in 21.54 seconds. Native acknowledgement arrived, no file was published and SQLite retained the reservation. |
| Combined dispatch | `TestMixedAgentZero` passed with simulated bridge responses. The live tests used an SDK client in place of a coding agent. |

The durations cover entire test cases. No paid provider was configured
for this fixture. A real combined mission still needs a configured model
and separately authorized usage.

### Native billing verification

A disposable v13 database created with `4948d9b` contained one failed
Codex attempt with 60 units held out of 100. The v14 CLI migrated the
database, showed 40 remaining and accepted a synthetic final charge of
35. It then showed 65 remaining with no hold. SQLite integrity and
foreign key checks passed. The [settlement tests](../internal/store/sqlite/native_bill_test.go)
exercise two database handles, replay, a deficit and contention for a
single record between native and workflow billing. Actual attribution
still requires operator review.

## Where the design holds

- The [entry point](../cmd/orch/main.go) constructs the [CLI](../internal/cli/cli.go).
  Concrete host and SQLite choices live in the CLI layer. The mission and
  policy packages import no internal adapters. The [host port](../internal/host/host.go)
  exposes probe, start, resume and stop with streamed events.
- [SQLite](../internal/store/sqlite/sqlite.go) stores missions, tasks,
  dependencies, events, attempts, notes and dispatches. Revision checks and
  event ordering are exercised by the [mission smoke test](../tests/mission-smoke.sh).
  Logical entities in the design do not each have a dedicated table.
- [Verification](../internal/verification) checks artifact contents separately
  from the host response. [Receipt handling](../internal/store/sqlite/verification.go)
  links the decision to a revision. Approval cannot establish the validity
  of a later edit.
- [Context compilation](../internal/contextpack) retains canonical JSON.
  Markdown and restricted TOON are model inputs. [Knowledge edges](../internal/knowledge/graph.go)
  are derived from journal data. [Turtle and SHACL](../ontology/README.md)
  support exchange and offline validation.

## Integration gaps

| Boundary | Observed path | Consequence |
| --- | --- | --- |
| Mission lifecycle | [Managed turns](CLI.md#managed-native-turns) bind an attempt to a workspace, session and budget. A [redirect](CLI.md#redirecting-a-native-mission) targets one successor. | The restart experiments run separately. Qualify provider interruption on the managed CLI before claiming live recovery. |
| Durable state | [Encrypted snapshots](../internal/continuity/state.go) use the filesystem. SQLite owns the managed reservation, cost and terminal event. | A crash can separate these writes. [Recover a staged result](CLI.md#recovering-a-staged-terminal-result) against the original attempt and keep uncertain spend reserved. |
| Worker isolation | [Native host isolation](../internal/host/isolation) confines writes. The host root can remain readable and the network available. | File mode 0600 cannot isolate a worker with the same UID. Exclude key and checkpoint paths from its mounts or use a separate identity before allowing untrusted workers. |
| Cost learning | [CLI context](CLI.md#managed-native-turns) can select charged SQLite attempts or a reviewed history file. | Separate reported and estimated costs, initial turns and resumes. Independent verification determines success. Matching metadata alone cannot prove a general saving. |
| Workflow composition | [Workflow steps](../internal/workflow/workflow.go), [batch tasks](../internal/coordination) and mission gates have distinct execution paths. | The v1 step format covers a bounded pipeline. ADR-004 remains open for the general workflow representation. |
| External provider | [7orchbridge](https://github.com/Y4NN777/7orchbridge) connects the [MCP adapter](CLI.md#agent-zero-browser-capture) to the native Agent Zero browser. | Offline capture and cooperative cancellation passed. Model-backed delegation and a combined live mission remain open. |

## Requirement map

### Mission and verification

| ID | Implemented scope and evidence | Remaining acceptance or limit |
| --- | --- | --- |
| FR01 | [Mission state](../internal/mission/mission.go) and SQLite revision guards | Recheck approved scope across native controller replacement. |
| FR02 | [Run and reconcile](CLI.md#run-a-local-fixture) with interrupted attempt state | Qualify [managed resumes](CLI.md#managed-native-turns) against live provider interruption. |
| FR03 | [Task DAG](../internal/mission/task.go) and verified batch dependencies | Exercise dependencies across heterogeneous native workers. |
| FR04 | [Parallel assignments](CLI.md#coordinated-local-assignments) and sequential workflows | General branching and bounded iteration with stop conditions. |
| FR05 | [Portable discovery](CLI.md#portable-skill-discovery) and host probes | Unified role, tool and plugin discovery. |
| FR06 | [Claude Code](verification/P0.4-claude-live.md) and [Codex](verification/P0.4-codex-live.md) launch and resume trials | Model routing and capability checks across installed versions. |
| FR07 | [Policy](../policies/README.md) and filesystem write controls | Verify read, credential and network restrictions per backend. |
| FR08 | [Process supervisor](../internal/execution/supervisor.go) and bounded concurrency | Automatic ingestion of late provider invoices. |
| FR09 | [Readiness](CLI.md#readiness-before-approval) and mandatory checks | Apply obligations to every workflow transition. |
| FR10 | [Receipt approval](CLI.md#verify-and-approve-a-trusted-local-fixture) bound to reviewed inputs | Group compatible decisions and reject ambiguous scopes. |
| FR11 | [Independent local checks](verification/P0.5-local.md) with failure evidence | Extend verifier profiles beyond supported fixtures. |
| FR12 | [Native working file checks](CLI.md#verify-native-working-files) and content digests | Revalidate the integrated result after a general patch merge. |
| FR13 | [Journal projection](../internal/cli/trace.go) and per-attempt observations | Reconcile cumulative provider counters against independent billing data. |
| FR14 | [Controller recovery](CLI.md#durable-controller-restart) and late supervisor receipts | Connect trusted supervisor evidence to managed missions. Unknown outcomes stay blocked. |
| FR15 | [Context sources](CLI.md#token-budgets-and-local-context) and [session revocation](CLI.md#scoped-mission-memory) | Previously exported copies cannot be withdrawn. |
| FR16 | [Reviewed profile changes](CLI.md#review-a-profile-change) in disposable profiles | Validate upgrades across real user customizations. |
| FR17 | [Matched native comparisons](verification/P0.6-native.md) and [transfer replay](verification/adaptive-context.md#transfer-to-a-different-workload) | Repeat across workloads before asserting a general cost benefit. |
| FR18 | [Machine output](CLI.md#machine-output) and smoke checks | Maintain compatibility across future command versions. |
| FR19 | [Scoped notes](CLI.md#scoped-mission-memory) with revision and sharing controls | Multi-user authorization and remote revocation. |
| FR20 | [Local DOM regression](CLI.md#local-workflow-checks) with Chrome | Reusable browser sessions and richer evidence capture. |

### Context, integration and operations

| ID | Implemented scope and evidence | Remaining acceptance or limit |
| --- | --- | --- |
| FR21 | [Typed profiles](../internal/policy/policy.go) and workload-specific format selection | Model fallback and role configuration. |
| FR22 | [Scoped notes and session search](CLI.md#scoped-mission-memory), on-demand extractive summaries and revocation across resume, graph, feedback and economic samples | [Managed resumes](CLI.md#adaptive-context) can insert summaries of prior selected notes. Raw transcript search remains outside this path. |
| FR23 | [Recurring workflows and timer ticks](CLI.md#recurring-local-workflows), allowances and mTLS delivery | Separate physical hosts and automated invoice ingestion. |
| FR24 | [Resumable workflow events](CLI.md#workflow-events), status, history, interruption and [remote status and cancellation](CLI.md#remote-supervision) | [Next-turn direction](CLI.md#authorizing-a-remote-redirect) supports a pinned remote peer. Withdrawal and resume stay local. Mid-turn steering remains open. |
| FR25 | [Local execution](../internal/execution) and [Docker v1 workflow tools](CLI.md#docker-provider-execution) | General mission containers and SSH backend conformance. A development container is a separate concern. |
| FR26 | [Local tools](../internal/workflow), explicit grants and [offline MCP registration](CLI.md#offline-client-registration) | Model-selected use and plugin configuration. |
| FR27 | [Batch ownership and fan-in](../internal/coordination), [approved multi-file edits](CLI.md#deletions-and-executable-modes) | General worker messaging and non-regular files. |
| FR28 | [Readiness checks](CLI.md#readiness-before-approval) and [isolated Git rollback](CLI.md#concurrent-git-integration) | General merge queue, release and deployment rollback. |
| FR29 | [Workflow checks](CLI.md#local-workflow-checks) and a [feature fixture](verification/P0.6-native.md) | Versioned procedures for the wider engineering catalogue. |
| FR30 | [Digest traces](../internal/cli/trace.go) and [evaluation records](../evals/results) | Configurable batch export, redaction review and compression. |
| FR31 | [Bootstrap](../scripts/bootstrap.sh), doctor and skill transfer | System upgrade, uninstall and environment migration. |
| FR32 | [Mission graph](CLI.md#mission-knowledge-graph) and [Go import graph](../internal/contextpack/graph.go) | Cross-language symbol resolution and incremental indexing. |
| FR33 | [Scoped message delegation](CLI.md#agent-zero-message-delegation) with fixture responses | Qualify model-backed responses and artifact export. |
| FR34 | [Direct digest](../providers/reference.sh) and [offline browser capture](../providers/agentzero/capture.go) | Additional typed actions with independent checks. |
| FR35 | [Provider v1 header](../internal/provider/provider.go) and optional configuration | Remote version and capability negotiation. |
| FR36 | Disposable isolated local calls | Project-specific remote environments and credential separation. |
| FR37 | [Dispatch state](../internal/store/sqlite/dispatch.go), timeouts and local interruption | Confirm termination externally before resolving uncertain remote work. |
| FR38 | Bounded provider output and decision IDs | Validate remote inputs and artifact provenance against exact revisions. |
| FR39 | [Isolated MCP relay](CLI.md#agent-zero-browser-capture) with a grant-bound browser operation | Demonstrate the same grants in embedded and managed modes. |
| FR40 | Local provider opt-in and status | Provider upgrade, diagnostics and resource accounting. |
| FR41 | [Mixed MCP fixture](#agent-zero-mixed-mode-evidence) and [local workflow](verification/P0.6-mixed.md) | Qualify real delegation and cross-session resource sharing. |
| FR42 | Local DOM and digest checks | Provider-backed desktop, terminal, browser and document conformance. |

### Skill lifecycle

| ID | Implemented scope and evidence | Remaining acceptance or limit |
| --- | --- | --- |
| SK01 | [Local catalogue](../internal/skill/catalog.go) | External and plugin indices. |
| SK02 | [Selected resource loading](../internal/skill/package.go) | Reuse across host sessions with invalidation. |
| SK03 | Local package metadata and path validation | Host compatibility across package variants. |
| SK04 | [Local install and update](../internal/skill/profile.go) | Search and retrieve from authenticated remote catalogues. |
| SK05 | Profile drift and intentional removal handling | Test distribution upgrades across profiles. |
| SK06 | Reviewed local changes | Authorized batch authoring and supporting-file edits. |
| SK07 | Preview and approval of staged package content | Remote proposal review and source trust. |
| SK08 | Local profile pins and locks | Enforce project overrides across managed writers. |
| SK09 | Profile history and restore | Cross-profile archival and migration. |
| SK10 | [Matched trials](../internal/skill/evaluation.go) and [mission feedback](CLI.md#mission-skill-feedback) | Discovery reasons and optional host self-reports are recorded separately from independent checks. Live adherence and causal contribution remain unproven. |
| SK11 | [Receipt-bound review](CLI.md#mission-skill-feedback) with criterion-based draft edits | Infer fixes beyond a regression checklist and validate them on independent missions. |
| SK12 | [Reviewed promotion](CLI.md#matched-skill-evaluation), [consolidation, archival and restore](CLI.md#consolidating-overlapping-skills) | Template tests cover compatible packages. Instruction semantics require review. |
| SK13 | [Offline native discovery](../skills/README.md#native-discovery-experiment) | Validate platform and prerequisite diagnostics across hosts. |
| SK14 | [Package transfer](../internal/skill/export.go) | Whole-profile migration and sharing policy. |

## How to recheck

Run `go list -f '{{.ImportPath}} {{join .Imports " "}}' ./internal/...`
to inspect direct dependencies. Use `go list -deps ./cmd/orch` to check
what ships in the executable. Inspect call sites with
`git grep -nE 'continuity\.(Begin|Reconcile)|contextpack\.Record' -- '*.go'`
and separate tests and evaluation binaries from CLI consumers.
Run the [common checks](../scripts/check.sh) and the targeted checks in the
[delivery plan](goals/2026-12-29-p1-p7.md). The native measurements linked
above are historical evidence with their own dates and limits.

## Agent Zero mixed-mode evidence

At orchestrator revision `4bdb2d9` with bridge `ffc986c`,
`TestMixedAgentZero` in `cmd/orch-mcp/with-bridge.sh` exercised a real
MCP server, the Go SDK over a Unix socket, grant policy and SQLite.
The socket fixture simulated both native responses. It verified
two permitted operations, rejection of a substituted message, prevention
of replay, independent budget reservations, a digest-checked JPEG and
a mission still awaiting independent evidence. The ordinary provider
fingerprint remains unchanged when delegation is disabled.

The pinned Agent Zero UI rejected an unauthenticated empty message
with 401 and an authenticated empty message with 400 at
`/api/api_message`. No model was called. The [offline checks](verification/managed-integration.md#session-isolation)
cover client registration and exclusion on one bound bridge session.
Model-backed mixed assignments, attachment export and native nested
delegation controls remain unqualified.

## Worker and billing evidence

The worker protocol at `50c5c43` uses the existing mutual TLS channel
with a separate worker grant. Claim ownership and allowance enforcement
are atomic in SQLite. The CLI at `21d7280` keeps local worker intent
and digest-only evidence. Review at `58f0e39` requires the owner's expected
final digest. Negative evidence at `0386db6` has a distinct review path.

The [delivery smoke test](../tests/delivery-smoke.sh) used two databases
and separate loopback controller processes. It exercised duplicate
refusal, acknowledgement recovery after restart, a wrong expected digest,
negative report delivery, a charge below the hold, lease renewal and
an operator stop during an isolated provider call. The interrupted
occurrence retained its hold. The test did not contact a billing API,
use a model or establish behavior across a real network partition.

The Docker test re-created both peers and recovered the stored worker
report before owner review. A client with supervision permission could
observe but could not cancel until the controller also granted supervision.
During a receiver outage a second timer tick completed and delivery was
unconfirmed. Both summaries arrived on retry. The inbox retained them
across restart with identical acknowledgements. A cancellation in the
controller database remained independent of the worker's local schedule.

For migration, a binary built from `3c581eb` scheduled two occurrences
and completed the first on a disposable schema v11 database. The CLI
with settlement at `f4f2d38` migrated that database to v13 and preserved
the first report and 60-unit reservation. After reconciling a synthetic
15-unit final charge, the next timer tick admitted the second occurrence.
The 100-unit allowance then showed 60 held, 15 charged and 25 available.
SQLite integrity and foreign-key checks passed. All amounts in this
fixture were integer billionths of one US dollar.
