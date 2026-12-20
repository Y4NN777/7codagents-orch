# Foundation (socle): scope and decisions

Revision 0.5. Aligned with design v0.6 and the P0.4 integration-hardening
artifact. This file records decisions and implementation evidence, not claims
of completed product behavior.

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
- streamed Host port with ordered single-pump event delivery, a shared adapter conformance suite, and Claude Code and Codex CLI adapters that probe, require a verified isolation boundary and deadline, normalize stream-json/JSONL events, stop the process group, and support stub-tested resume (P0.4, deterministic stubs only);
- payload digest/size policy and bounded/spooled event delivery (P0.4 integration);
- SQLite schema v4 host attempt/native-session identity, idempotent host observation persistence and fake-host wiring into `mission run` (P0.4 integration);
- fail-closed bubblewrap-style isolation boundary probing (with bounded launcher diagnostics), explicit stdin/process-identity handling, opt-in `--isolate` local wrapping and explicit non-default gated native mission wiring, plus an opt-in live smoke harness, disposable-VM validation of real `bwrap` filesystem-write confinement, and owner-authorized live smoke attempts that failed before a successful turn (P0.4 integration follow-up).

Not implemented or not verified: a general worker sandbox or network
isolation (local fixture execution remains file coordination, and the
bubblewrap-style boundary confines filesystem writes and process namespaces in
a disposable VM but leaves the host root readable, does not isolate the
network, and remains fail-closed on the host where `bwrap` cannot map uids);
host enforcement; successful live-host behavior, compatibility, cost or
resume verification (authorized live smoke attempts failed on an expired
Claude login, Codex read-only `CODEX_HOME` and Codex account usage limit; no
live turn succeeded); default/automatic wiring of Claude Code or Codex
into `mission run`; native host output verification; dependency-aware task
dispatch, approval policy, independent verifier receipts, ontology,
evaluations, external agent delegation or direct capabilities. Local fixture
execution is advisory in effect even when the CLI does not use a separate
consent flag; it does not establish a completed feature mission.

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
| ADR-015 | Agent Zero is the initial optional external provider. | accepted | Reuse its operational infrastructure without replacing the core or native coding agents. |
| ADR-032 | P0.4 follow-up validation: real `bwrap` filesystem-write confinement was validated in a disposable Ubuntu 26.04 VM (`bubblewrap 0.11.1`, `uidmap`, Go `1.26.8`, unprivileged user namespace restriction disabled in the VM only), not on the host where `bwrap` still fails and paths fail closed. In the VM, `mission run --host local --isolate` recorded the wrapped argv, allowed only workspace writes, mounted fresh `/tmp`, kept the host root readable and left the network namespace unchanged. Owner-authorized live smoke attempts with resume (`0.50 USD` cap per adapter, `120 s`) were executed with temporary copied logins and failed before a successful turn: Claude reported an expired/time-limited login, Codex needed a writable `CODEX_HOME` under the boundary and reported an account usage limit when given one in a writable diagnostic workspace. No live native launch or resume succeeded; no host boundary claim or automatic native wiring is promoted. | accepted; amends ADR-029–031 | Records VM-only enforcement and honest live-attempt failures; defines account re-authentication, quota and writable per-run Codex state as the next gate before capability claims. |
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
- `docs/verification/P0.4-live-smoke-template.md`: fill-in template for a future successful owner-authorized live smoke; not evidence of live support.
- `.github/workflows/check.yml`: invokes the common `scripts/check.sh` entry point.
- `docs/ai-usage/`: provenance and unverified risks.

The v0.6 document revision did not establish provider support. P0.3 adds local
fixture evidence only; neither record covers external provider integration or
improvement over direct agent execution.

## Next step

P0.4 integration hardening is implemented and deterministically tested:
payload/delivery limits, schema v4 observation persistence, fake-host mission
wiring, fail-closed isolation/deadline/stdin handling, resume conformance,
Claude Code and Codex adapters (stub-tested only), isolation diagnostics,
opt-in local `--isolate` wrapping and explicit non-default gated native
mission wiring. Real `bwrap` filesystem-write confinement was validated in a
disposable VM, and owner-authorized live smoke attempts were executed there
but failed before a successful turn (expired Claude login; Codex read-only
`CODEX_HOME` and account usage limit). The next gated step is resolving those
account and state-directory blockers and recording a successful owner-authorized
live smoke with environment, cost and observed behavior in a new verification
record; only evidence from that record could justify
upgrading native capability claims or promoting the explicit opt-in native
path to default/automatic wiring. P0.5 enforces policy and independent
verification; P0.6 exercises the first mixed-mode mission. Retain the full
capability vision and claim only observed guarantees.
