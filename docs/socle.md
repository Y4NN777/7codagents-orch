# Foundation (socle): scope and decisions

## P0 closed · 2026-12-29

The [first managed feature mission](ARCHITECTURE.md#first-implementation-slice)
passed on Linux. The controller ran a scoped assignment, checked the artifact
independently and required approval of the current receipt. Recovery after
controller loss required reconciliation and an explicit new attempt.

| Milestone | Observed result |
| --- | --- |
| P0.1–P0.3 | CLI, SQLite journal, task graph validation, disposable Git workspaces, supervision and crash reconciliation passed the local checks. |
| P0.4 | [Claude Code](verification/P0.4-claude-live.md) and [Codex](verification/P0.4-codex-live.md) each completed an authorized launch and resume pair. |
| P0.5 | [Mission policies](../policies/README.md) gate profiled launches and review. [Local checks](verification/P0.5-local.md) and [isolated native checks](verification/P0.5-native.md) bind approval to a tested artifact and revision. |
| P0.6 | The [offline mixed mission](verification/P0.6-mixed.md) and [native trials](verification/P0.6-native.md) exercised delegation followed by a direct file digest. All eight matched edits passed, including four managed missions with scripted approval. |
| P0.6.1 | The [offline comparison](../evals/README.md) rejects absent or nonpositive durations and malformed SHA-256 evidence. Both published series still reproduce the original results. |

### Limits of the evidence

Native runs require explicit opt-in. The worker boundary restricts writes
but leaves the host root readable and the network accessible. The isolated
verifier runs separately. The smoke tests cover a single resume per adapter.
Transparent recovery of a native conversation after a controller restart,
verification across new native commits, automatic dependency scheduling and
general external tool orchestration remain outside this demonstration.

The two matched pairs per host cover one task. Claude reported USD costs.
Codex costs are estimates and the failed Codex pilot has unknown spend.
No general cost advantage or hard provider billing limit is established.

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
- SQLite mission store, optimistic state transitions, per-mission event journal and task DAG validation (P0.2);
- disposable Git workspaces, synchronous Linux process-group supervision, durable attempts, signal cancellation and crash reconciliation (P0.3);
- tri-state process liveness, fail-closed reconciliation and schema v3 attempt integrity (P0.3 audit);
- streamed Host port, adapter conformance tests, bounded payloads and event delivery, schema v4 attempt identity and idempotent observations (P0.4);
- opt-in native hosts, verified workspace write confinement and disposable Codex state (P0.4);
- versioned policies, pinned checks and receipt approval (P0.5);
- mixed operations, exclusive fixture sessions and matched native comparisons (P0.6–P0.6.1).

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
| ADR-015 | Agent Zero is the initial optional external provider. | accepted | Use [7orchbridge](https://github.com/Y4NN777/7orchbridge) for runtime integration. Keep mission control and native coding agents here. |
| ADR-032 | P0.4 follow-up validation: real `bwrap` filesystem-write confinement was validated in a disposable Ubuntu 26.04 VM (`bubblewrap 0.11.1`, `uidmap`, Go `1.26.8`, unprivileged user namespace restriction disabled in the VM only), not on the host where `bwrap` still fails and paths fail closed. In the VM, `mission run --host local --isolate` recorded the wrapped argv, allowed only workspace writes, mounted fresh `/tmp`, kept the host root readable and left the network namespace unchanged. Owner-authorized live smoke attempts with resume (`0.50 USD` cap per adapter, `120 s`) were executed with temporary copied logins and failed before a successful turn: Claude reported an expired/time-limited login, Codex needed a writable `CODEX_HOME` under the boundary and reported an account usage limit when given one in a writable diagnostic workspace. No live native launch or resume succeeded; no host boundary claim or automatic native wiring is promoted. | accepted; amends ADR-029–031 | Records VM-only enforcement and honest live-attempt failures; defines account re-authentication, quota and writable per-run Codex state as the next gate before capability claims. |
| ADR-033 | P0.4 follow-up disposable Codex state and free verification: Codex `Options.StateSource`/`StateRoot` (CLI `ORCH_CODEX_HOME`/`ORCH_CODEX_STATE_ROOT`; live test overrides `ORCH_LIVE_SMOKE_CODEX_HOME`/`ORCH_LIVE_SMOKE_CODEX_STATE_ROOT`) copy a configured state source (`ORCH_CODEX_HOME` or existing `~/.codex`) into a fresh mode-0700 per-run directory outside the workspace, skip symlinks and special files, bound copied files to 1 MiB each and 8 MiB total, override `HOME` and `CODEX_HOME`, bind the directory writable through the shared isolation boundary (`ArgsWithWritable` after the fresh `/tmp` mount, validated by symlink-resolving `ValidateWritable` that rejects root and workspace overlap), and remove it after success, failure, start failure or `Preflight`. State is not retained between runs, so Codex native resume relying on local state is unverified and not guaranteed. The live harness adds free `TestLiveCheck`/`--check` preflight (probe, boundary, adapter state readiness), refuses before probe/launch when proxy variables present in the environment are missing from `ORCH_LIVE_SMOKE_ENV_KEYS`, and restricts usage diagnostics to numeric counters with plain key names. `ORCH_VERIFY_ISOLATION=1 scripts/verify-isolation.sh` reproducibly checks local `--isolate` writes, confinement, namespace invariants, recorded wrapped argv, escape absence and local probes with no provider call; it fails closed. In the VM the real-boundary disposable-state test, Codex/Claude free checks with temporary fake Codex state and the verification script passed; on this host `--check` and the script failed closed on `bwrap` uid-map denial. No live provider call was made. | accepted; amends ADR-029–032 | Unblocks Codex's writable-home requirement without placing credentials in the workspace or modifying the source, and adds reproducible local and preflight verification without claiming live compatibility or persistence. |
| ADR-034 | P0.4 dev container verification: `.devcontainer/Dockerfile` provides Go `1.24`, Git and `bubblewrap` without agent CLIs or credentials, and `.devcontainer/devcontainer.json` mounts the workspace, sets `remoteEnv.PATH` for Go and `safe.directory` for the mounted repository, and adds `--cap-add=SYS_ADMIN`, `--security-opt=apparmor=unconfined` and `--security-opt=seccomp=unconfined` so nested `bwrap` can create namespaces. This is a development environment, not a hardened security boundary; untrusted code and credentials must not be placed in it. On this Linux Docker host, `@devcontainers/cli@0.80.0` started the container, `./scripts/check.sh` and `ORCH_VERIFY_ISOLATION=1 ./scripts/verify-isolation.sh` passed, and free `scripts/live-smoke.sh --check` passed for Claude Code and Codex when operator-provided CLIs (no credentials) and fake Codex state were present. No live provider call was made; authentication, live turns, resume, cost and the host `bwrap` path remain unverified. | accepted; amends ADR-032–033 | Replaces the VM-centric verification path with a reproducible Docker dev container, records its required capability/security tradeoff honestly, and keeps live compatibility unclaimed. |
| ADR-016 | Support both A (auxiliary delegation) and B (direct invocation without auxiliary model for deterministic operations). | accepted | Complementary use cases; no silent fallback. |
| ADR-017 | 7 owns mission state, policy, resource accounting and verification; the provider owns its native runtime. | accepted | Single authority for mission outcomes; provider output is an observation. |
| ADR-018 | Integrate via ports and adapters, without mandatory fork or Python in the first-party core. | accepted | Preserve native hosts and allow alternative providers. A separately packaged upstream extension may be evaluated. |
| ADR-019 | Dedicated, version-pinned Docker environment for initial integration experiments. | provisional | Reuse existing distribution; measure isolation, resource use and lifecycle. No privileged host access by default. |
| ADR-020 | Direct bridge protocol and implementation. | open | Compare supported runtime API, separately packaged extension and direct protocol access; prove no auxiliary model invocation. |
| ADR-021 | External operation cancellation, isolation, leases and recovery guarantees. | open | Require negative and interruption tests; unsupported mandatory controls refuse execution. |
| ADR-022 | The 2026-12-14 P0.3 fixture slice used exported snapshot copies, a kernel controller lock, advisory consent, cancellation-request files and schema v2 run records. | superseded for the integrated build by ADR-023/024 | Its history and verification record are preserved. The integration selected the separately audited implementation below rather than running two parallel mission engines. |
| ADR-023 | The integrated P0.3 workspace is a Git-initialised copy of an explicit source tree at an explicit destination (`--source`, `--workspace`), kept after every recorded outcome; a fresh copy is removed only when setup fails before an attempt exists. It is file coordination, not a sandbox. A worker runs synchronously in its own process group with a minimal environment; timeout and SIGINT/SIGTERM terminate the group with SIGTERM, then SIGKILL after a grace period. Identity is `boot_id:starttime` from `/proc`; missing, mismatched or zombie processes are dead, and unreadable process state is unknown. Outcomes `exited`, `failed`, `timed_out`, `cancelled`, `signaled` map to `Verifying`, `Failed`, `Failed`, `Cancelled`, `Failed`; `lost` is only set by reconciliation and maps to `Interrupted`. The CLI exits 0 for a clean exit, 1 for failed/timed_out/signaled, 2 for usage, 3 for refusal/cancellation and 5 for lost/unverifiable/stale state. | accepted | Keeps P0.3 honest and testable without claiming isolation; the store owns its outcome type so persistence does not import process supervision. |
| ADR-024 | P0.3 audit hardening: Git baseline commands use a clean allowlisted environment; canonical paths reject symlinked roots and overlap; `.orch` and `.orch-workspace` are reserved; all copied files are force-added and modes are restored after umask; the workspace marker is verified before removal. The supervisor arms its timeout at spawn, passes a context to `OnStart`, signals the direct child as well as its group, bounds the post-SIGKILL wait, and cleans remaining group members after any exit. Liveness is tri-state (`alive`, `dead`, `unknown`); reconciliation refuses `alive` (exit 3) and `unknown` or an unrecorded PID (exit 5 `attempt_unverifiable`) unless `--force` is explicit, and never force-closes a live process. At most one attempt is active per mission: generic transitions are refused while an attempt is active, and `mission run` accepts any state with an edge to `Running` (`Ready`, `Verifying`). Results are validated for outcome/code/signal consistency and schema v3 enforces integrity. Human mode prints a minimal text rendering for every command; `--json` is unchanged. | accepted | Closes the concrete P0.1–P0.3 audit findings without claiming a sandbox, workload isolation or worker-output verification. |
| ADR-025 | P0.4 selects Claude Code as the first native host adapter behind the streamed `Host` port (`Probe`, `Start`, `Resume`, `Stop`, events channel). The adapter invokes `claude -p --output-format stream-json --verbose --permission-mode <default\|acceptEdits\|plan>` with the prompt on stdin, no shell, a minimal environment plus explicit extra entries, and refuses bypass modes. It maps init/assistant/tool-use/result records to normalized events, preserves malformed or unknown records as opaque events, and terminates the spawned process group with SIGTERM then SIGKILL on stop or deadline. A deterministic stub executable drives the adapter tests; no real Claude call is made by checks. The adapter is not a sandbox and is not yet wired into mission execution or the SQLite attempt store. | accepted; amended by ADR-027–030 | First real host boundary with honest capabilities, deterministic negative tests and no paid calls in CI. |
| ADR-026 | P0.4 audit hardening: `LaunchSpec` accepts optional controller-assigned `RunID`/`Attempt`; a single pump owns the public event channel and producers assign sequence plus enqueue under one lock, so delivery order equals sequence and a slow or absent consumer cannot block supervision or `Stop`. Active runs are pruned and completed identities keep at most 1024 tombstones; `Stop` validates run ID, attempt and host for active and completed runs. Lines over 1 MiB are fully drained and reported opaquely without closing the stream; reaping failure reports outcome `unknown` with `reap_failed` and is returned by `Stop`. `run.terminated` carries a canonical `outcome`; Claude also reports `result` (`success`, `error`, `missing`, `duplicate`) separately from OS exit. `Probe` validates environment entries, uses a credential-free `ProbeEnv` distinct from launch `Env`, bounds descendant pipe-holders with `WaitDelay` and process-group cleanup, reports launch/event-stream `advisory` because only `--version` was probed, and reports `stop` as `enforced` for local process-group control only. CLI tests inject a deterministic host instead of executing a real `claude` binary. | accepted; amended by ADR-027–030 | Closes the concrete adversarial-review defects with stub regressions; still no mission wiring, live call, redaction policy, durable observation store or sandbox. |
| ADR-027 | P0.4 payload and delivery limits: adapters apply a payload policy before delivery. Default `ContentDigest` recursively replaces free-form content fields with `<key>_bytes` and `<key>_sha256`, digests strings over 4 KiB, caps payloads at 64 KiB and falls back to a `payload_omitted` summary carrying safe control fields plus size/digest. `ContentRaw` is explicit opt-in and still bounded. Delivery keeps 64 events in memory and spills overflow to an unlinked temporary spool up to 8 MiB soft/64 MiB hard bound, retaining the terminal event and reporting dropped observations as `events_dropped`/`spool_failed` in that terminal event. No new fields are added to `mission.Event`; `event.schema.json` remains unchanged. | accepted | Bounds memory and native-content exposure before durable persistence; tests cover leak prevention, bounds, overflow and terminal retention. Digesting is not general secret detection. |
| ADR-028 | P0.4 durable host observation identity and fake mission wiring: schema v4 adds `attempts.host`, `attempts.native_session_id`, `events.host_event_id`, `events.host_sequence` and a partial unique index on `events(run_id, attempt, host_event_id)` for non-empty host event IDs. The store exposes `BeginHostRun`, `RecordNativeSession` (idempotent for same value, conflict for different) and `AppendObservation` (idempotent by host event identity, rejects control/mission event types and inactive attempts); conflicts return `ErrIdentityConflict`/`ErrObservationConflict`. `mission run --host fake` accepts `--scenario`, `--assignment` and simulated argv, persists the host attempt, and has the controller own `run.started`/`run.terminated` while appending adapter observations and caching native session IDs. Native hosts remain refused by `mission run`; the local path is unchanged and not a sandbox. | accepted | Durable, idempotent host observations and a deterministic end-to-end fake mission path without paid calls; no worker-output verification claim. |
| ADR-029 | P0.4 native launch hardening and resume conformance: Claude and Codex `Start`/`Resume` require a non-zero future deadline and a verified bubblewrap-style boundary resolved from `IsolationPath` or `bwrap` on `PATH`. A shared `internal/host/isolation` package wraps commands with read-only root, fresh `/proc`, `/dev` and `/tmp` before the workspace bind/chdir, probes with a harmless `true` under minimal environment, and fails closed with `ErrIsolationUnavailable`; it does not unshare the network. The prompt is written through an explicit stdin pipe with a closer on termination; handles and `run.started` expose PID and `/proc` `boot_id:starttime` identity. `ResumeSpec` requires controller `RunID`, workspace, prompt, a valid native session ID and deadline; Claude uses fixed `--resume` argv and Codex `exec resume`, missing/malformed specs return `ErrInvalidSpec` rather than a fresh launch, and conformance requires fixtures when resume is claimed. Both adapters report launch/resume/event-stream `advisory` and stop `enforced`, stub-tested only. The local `bwrap` failed here (`setting up uid map: Permission denied`), so real boundary enforcement is unverified. | accepted | Fail-closed isolation/deadline/stdin behavior with deterministic boundary-stub tests and honest resume semantics without overclaiming live support. |
| ADR-030 | P0.4 Codex adapter and opt-in live smoke: `internal/host/codex` runs fixed `codex exec --json --sandbox workspace-write --skip-git-repo-check -` (resume: `codex exec resume --json --skip-git-repo-check <session> -`) with the prompt on stdin, normalizes known JSONL records, preserves unknown/malformed records opaquely, shares isolation/deadline/identity/payload/delivery behavior with Claude, and passes the shared conformance suite against a deterministic stub. `orch host list` includes Codex and `orch host probe --adapter codex` probes it; real CLI flags, schema and resume are unverified. `scripts/live-smoke.sh` plus `internal/host/hosttest/live.go` (behind the `live` build tag) provide an opt-in live Claude/Codex harness requiring explicit double opt-in, adapter, budget up to 10 USD and bounded timeout, logging environment/lifecycle/cost metadata under the digest policy. It refuses by default, is excluded from checks, and has not been authorized or executed; `docs/verification/P0.4-live-smoke-template.md` records the required evidence fields. | accepted | Adds the second host through the same boundary and prepares an auditable live verification path without any paid call in CI or during this increment. |
| ADR-031 | P0.4 follow-up limits: `host.Capabilities.Detail` exposes isolation probe failure in `host list`/`host probe` and native `mission run` refusals; the boundary probe includes up to 512 bytes of launcher stderr so environment failures such as `bwrap: setting up uid map: Permission denied` are diagnosable without credentials. `ORCH_ISOLATION` selects the boundary path (empty means `bwrap` from `PATH`). `mission run --host claude|claude-code|codex` is gated behind explicit `--native-opt-in`, positive `--timeout`, `--prompt` or `--prompt-file` (up to 64 KiB, no argv, prompt kept out of the attempt journal and errors) and a successful local probe before workspace/state creation; without opt-in it is a usage error, and the path is deterministic injected-host tested only. `mission run --host local --isolate` wraps local worker argv in the shared probed boundary before `BeginRun`, records wrapped argv and fails with exit 4 before state on boundary failure. The boundary is filesystem-write confinement only: host root remains readable, network is not isolated and real `bwrap` enforcement remains unvalidated here. | accepted; amends ADR-028–030 | Makes isolation unavailability diagnosable and adds explicit non-default guarded paths without claiming live-verified native support, default automatic wiring or a general sandbox. |

## Evidence

- `docs/verification/P0.1.md`: bootstrap evidence and limits.
- `docs/verification/P0.2.md`: 55 reported passing tests, race detector, CLI acceptance, driver spike and limitations; artifact `6fde9ae`.
- `docs/verification/P0.3-pre-integration.md`: historical 2026-12-14 fixture slice in an independent devvm; code artifact `49bb7c4`, superseded by the integrated implementation.
- `docs/verification/P0.3.md`: integrated P0.3 workspace, supervisor, cancellation and reconciliation evidence.
- `docs/verification/P0.3-audit.md`: post-audit hardening evidence, including the bounded SQLITE_BUSY retry.
- `docs/verification/P0.3-integration.md`: merge, final verification and CI evidence for the integrated artifact.
- `docs/verification/P0.4-claude-host.md`: P0.4 Claude Code adapter, initial stub conformance and observed limits.
- `docs/verification/P0.4-hardening.md`: adversarial-review hardening of the Claude adapter, event pump, identity and probe, with deterministic regression evidence and remaining limits.
- `docs/verification/P0.4-integration.md`: P0.4 integration hardening evidence for payload/delivery policy, schema v4 durable observations and fake mission wiring, isolation/deadline/stdin requirements, resume conformance, Codex adapter and the unexecuted live smoke harness.
- `docs/verification/P0.4-limits.md`: follow-up evidence for isolation probe diagnostics, gated non-default native mission wiring and opt-in local `--isolate`, with observed limits.
- `docs/verification/P0.4-vm-live-attempt.md`: disposable-VM validation of real `bwrap` filesystem-write confinement, real CLI probes, and owner-authorized live smoke attempts that failed before a successful turn (expired Claude login, Codex read-only `CODEX_HOME` and account usage limit).
- `docs/verification/P0.4-isolation-verification.md`: disposable Codex state tests including a real-boundary VM pass, free `--check` live preflight pass in the VM with temporary fake state and fail-closed result on the host, reproducible `verify-isolation.sh` VM pass and host fail-closed result, with no live provider call.
- `docs/verification/P0.4-devcontainer.md`: Docker dev container build and start, `check.sh` and `verify-isolation.sh` passes inside the container, and free Claude/Codex `--check` passes with operator-provided CLIs and fake Codex state; no provider call or credential.
- `docs/verification/P0.4-live-smoke-template.md`: fill-in template and dev-container runbook for a future successful owner-authorized live smoke; not evidence of live support.
- `.github/workflows/check.yml`: invokes the common `scripts/check.sh` entry point.
- `docs/ai-usage/`: provenance and unverified risks.

### P0.6.1 closure checks

The audit of 4dcf4db reproduced two errors. Removing one direct Claude
duration reduced the reported mean from 9,670.5 to 4,843 ms. Replacing the
digest with an invalid string still counted the trial as passed. The
published records themselves were intact.

On 8a4a343, `ORCH_VERIFY_ISOLATION=1 go test -race ./evals/native -count=1`
and `go build ./...` passed. Seven malformed cases that previously emitted
summaries now return errors without partial output. A failed trial can lack
an artifact and still contributes its time and known charge. Unknown charges
remain unknown. The digest check validates the recorded format. The original
temporary workspaces are no longer available for rehashing.

Earlier VM and container records describe those environments at the time of
each experiment. The successful live runs linked above used separate
authorized local profiles. The closure checks use existing records offline.

## After P0

The [P1–P7 delivery plan](goals/2026-12-29-p1-p7.md) maps post-P0 labels
to the SRS. P1 added [local skills](../skills/README.md) and offline
discovery checks for two native CLIs. Remote catalogue acquisition, bulk
editing, profile migration and authenticated model use remain unverified.

P2 adds a [bounded batch host](CLI.md#coordinated-local-assignments) for
trusted, deterministic Bash tasks. Only declared prerequisite outputs
cross the read-only assignment boundary. The controller owns the results
directory, records assignment events and requires independent verification.
The first scope excludes arbitrary source patch merging, multi-provider
dispatch, remote merge queues, deployment and automatic rollback.

P3 adds [mission trace and scoped memory](CLI.md#scoped-mission-memory)
for FR15, FR19, FR22 and FR32. The mission journal and operator summaries
are the sources. No transcript ingestion, automated summarization,
symbol index, remote sharing or multi-tenant access control is provided.

P4 adds [matched reference evaluation](CLI.md#matched-skill-evaluation)
and an opt-in reviewed promotion path. SK10–12 and FR17/30 remain partial.
This measures a template consumer only. Model-use telemetry, automated
proposal authoring, merging redundant skills and compressed export remain open.

P5 adds [typed local checks](CLI.md#local-workflow-checks) for FR20,
FR21, FR26 and FR29. On Linux amd64 with Chrome and Bubblewrap,
`ORCH_VERIFY_BROWSER=1 go test -race -count=1 ./internal/workflow -v`
passed TestBrowserRegression. The disabled Save control failed the DOM
assertion as expected. Enabling it with page JavaScript passed. A separate
headless-shell probe timed out without a DOM. Only installed Chrome was
validated. Model routing, plugin discovery and the complete engineering
workflow catalogue remain open.

P6 adds an [optional local process provider](CLI.md#optional-process-provider).
The delegated fixture is deterministic. Direct digest execution uses no model.
The version header identifies the local contract only. The later [bridge qualification](verification/managed-integration.md#offline-bridge-recheck-on-schema-v15)
covers direct MCP capture on an isolated Agent Zero instance. A model-backed
mixed assignment and cross-session resource sharing remain unqualified.

P7 adds [one-time workflow scheduling](CLI.md#one-time-scheduling-and-supervision)
with a foreground waiter, cancellation, bounded session history and local
capability reporting. Local timeouts and single-use claims apply. Later increments added [recurring workflows](CLI.md#recurring-local-workflows),
transactional allowances, [result delivery](CLI.md#result-delivery) and
[resumable workflow events](CLI.md#workflow-events). A timer or foreground
process must drive execution and delivery. Two containers on one physical
machine exercised the mTLS channel. Separate-host conformance and interactive
redirection of an active external process remain open.

The [native P1–P7 experiment](verification/P1-P7-native.md) connected
these local increments across four Claude Code to Codex handoffs. The
restricted TOON renderer remains experimental. A smaller table did not
produce a consistent cost advantage across providers.

[Adaptive compilation](CLI.md#adaptive-context) now covers the mission
goal and scoped knowledge notes. The compiler keeps canonical JSON and
can send reviewed Markdown, JSON or fixed-schema TOON to native hosts.
[Long trials](verification/adaptive-context.md) measure fidelity, context
size and full-turn usage.

[Session context](CLI.md#token-budgets-and-local-context) adds local
tokenizer estimates, profile documents, skill selection and a static Go
import graph to preview and launch. An embedded controller can carry
fingerprints across verified native resumes. The [five-turn comparison](verification/session-context.md)
covers edited artifacts and stopped attempts. [Durable checkpoints](CLI.md#durable-controller-restart) allow a new
controller to resume confirmed turns under the same native identity.
[Knowledge projections](CLI.md#mission-knowledge-graph) and [empirical
selection](CLI.md#cost-aware-selection) are opt-in. Unconfirmed effects,
host profile loss and exact provider-side accounting require separate
reconciliation.

### Controller integration status

The [implementation review](implementation.md) distinguishes the shipped
CLI from the Go controller and native experiments. Private restart records
now require a separate key. A verified stage can be consumed once by a
new controller. An interrupted attempt needs a trusted matching supervisor
receipt and a fresh artifact digest. The SQLite reservation is atomic with admission of a pending
[next-turn redirect](CLI.md#redirecting-a-native-mission). The protected
filesystem checkpoint and database still require reconciliation across
a crash. See the [operator
contract](CLI.md#durable-controller-restart) before starting a new session.
Historical verification records retain the behavior of their tested versions.
