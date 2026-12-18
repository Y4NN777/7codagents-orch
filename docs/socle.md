# Foundation (socle): scope and decisions

Revision 0.4. Aligned with design v0.6 and the integrated P0.3 artifact. This
file records decisions and implementation evidence, not claims of completed
product behavior.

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
- streamed Host port with ordered single-pump event delivery, a shared adapter conformance suite, and a Claude Code CLI adapter that probes, launches, normalizes stream-json events and stops the process group (P0.4, stub-tested only; hardened after adversarial review).

Not implemented: worker sandbox or native isolation, payload redaction/content
policy, durable native observation persistence, Codex adapter, Claude Code
resume, wiring native host runs into mission execution, opt-in live-host
verification, dependency-aware task dispatch, approval policy, independent
verifier receipts, ontology, evaluations, external agent delegation or direct
capabilities. Local fixture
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
| ADR-016 | Support both A (auxiliary delegation) and B (direct invocation without auxiliary model for deterministic operations). | accepted | Complementary use cases; no silent fallback. |
| ADR-017 | 7 owns mission state, policy, resource accounting and verification; the provider owns its native runtime. | accepted | Single authority for mission outcomes; provider output is an observation. |
| ADR-018 | Integrate via ports and adapters, without mandatory fork or Python in the first-party core. | accepted | Preserve native hosts and allow alternative providers. A separately packaged upstream extension may be evaluated. |
| ADR-019 | Dedicated, version-pinned Docker environment for initial integration experiments. | provisional | Reuse existing distribution; measure isolation, resource use and lifecycle. No privileged host access by default. |
| ADR-020 | Direct bridge protocol and implementation. | open | Compare supported runtime API, separately packaged extension and direct protocol access; prove no auxiliary model invocation. |
| ADR-021 | External operation cancellation, isolation, leases and recovery guarantees. | open | Require negative and interruption tests; unsupported mandatory controls refuse execution. |
| ADR-022 | The 2026-12-14 P0.3 fixture slice used exported snapshot copies, a kernel controller lock, advisory consent, cancellation-request files and schema v2 run records. | superseded for the integrated build by ADR-023/024 | Its history and verification record are preserved. The integration selected the separately audited implementation below rather than running two parallel mission engines. |
| ADR-023 | The integrated P0.3 workspace is a Git-initialised copy of an explicit source tree at an explicit destination (`--source`, `--workspace`), kept after every recorded outcome; a fresh copy is removed only when setup fails before an attempt exists. It is file coordination, not a sandbox. A worker runs synchronously in its own process group with a minimal environment; timeout and SIGINT/SIGTERM terminate the group with SIGTERM, then SIGKILL after a grace period. Identity is `boot_id:starttime` from `/proc`; missing, mismatched or zombie processes are dead, and unreadable process state is unknown. Outcomes `exited`, `failed`, `timed_out`, `cancelled`, `signaled` map to `Verifying`, `Failed`, `Failed`, `Cancelled`, `Failed`; `lost` is only set by reconciliation and maps to `Interrupted`. The CLI exits 0 for a clean exit, 1 for failed/timed_out/signaled, 2 for usage, 3 for refusal/cancellation and 5 for lost/unverifiable/stale state. | accepted | Keeps P0.3 honest and testable without claiming isolation; the store owns its outcome type so persistence does not import process supervision. |
| ADR-024 | P0.3 audit hardening: Git baseline commands use a clean allowlisted environment; canonical paths reject symlinked roots and overlap; `.orch` and `.orch-workspace` are reserved; all copied files are force-added and modes are restored after umask; the workspace marker is verified before removal. The supervisor arms its timeout at spawn, passes a context to `OnStart`, signals the direct child as well as its group, bounds the post-SIGKILL wait, and cleans remaining group members after any exit. Liveness is tri-state (`alive`, `dead`, `unknown`); reconciliation refuses `alive` (exit 3) and `unknown` or an unrecorded PID (exit 5 `attempt_unverifiable`) unless `--force` is explicit, and never force-closes a live process. At most one attempt is active per mission: generic transitions are refused while an attempt is active, and `mission run` accepts any state with an edge to `Running` (`Ready`, `Verifying`). Results are validated for outcome/code/signal consistency and schema v3 enforces integrity. Human mode prints a minimal text rendering for every command; `--json` is unchanged. | accepted | Closes the concrete P0.1–P0.3 audit findings without claiming a sandbox, workload isolation or worker-output verification. |
| ADR-025 | P0.4 selects Claude Code as the first native host adapter behind the streamed `Host` port (`Probe`, `Start`, `Resume`, `Stop`, events channel). The adapter invokes `claude -p --output-format stream-json --verbose --permission-mode <default\|acceptEdits\|plan>` with the prompt on stdin, no shell, a minimal environment plus explicit extra entries, and refuses bypass modes. It maps init/assistant/tool-use/result records to normalized events, preserves malformed or unknown records as opaque events, and terminates the spawned process group with SIGTERM then SIGKILL on stop or deadline. Resume is reported unsupported until conformance covers it. A deterministic stub executable drives the adapter tests; no real Claude call is made by checks. The adapter is not a sandbox and is not yet wired into mission execution or the SQLite attempt store. | accepted | First real host boundary with honest capabilities, deterministic negative tests and no paid calls in CI. |
| ADR-026 | P0.4 audit hardening: `LaunchSpec` accepts optional controller-assigned `RunID`/`Attempt`; a single pump owns the public event channel and producers assign sequence plus enqueue under one lock, so delivery order equals sequence and a slow or absent consumer cannot block supervision or `Stop`. Active runs are pruned and completed identities keep at most 1024 tombstones; `Stop` validates run ID, attempt and host for active and completed runs. Lines over 1 MiB are fully drained and reported opaquely without closing the stream; reaping failure reports outcome `unknown` with `reap_failed` and is returned by `Stop`. `run.terminated` carries a canonical `outcome`; Claude also reports `result` (`success`, `error`, `missing`, `duplicate`) separately from OS exit. `Probe` validates environment entries, uses a credential-free `ProbeEnv` distinct from launch `Env`, bounds descendant pipe-holders with `WaitDelay` and process-group cleanup, reports launch/event-stream `advisory` because only `--version` was probed, and reports `stop` as `enforced` for local process-group control only. CLI tests inject a deterministic host instead of executing a real `claude` binary. | accepted | Closes the concrete adversarial-review defects with stub regressions; still no mission wiring, live call, redaction policy, durable observation store or sandbox. |

## Evidence

- `docs/verification/P0.1.md`: bootstrap evidence and limits.
- `docs/verification/P0.2.md`: 55 reported passing tests, race detector, CLI acceptance, driver spike and limitations; artifact `6fde9ae`.
- `docs/verification/P0.3-pre-integration.md`: historical 2026-12-14 fixture slice in an independent devvm; code artifact `49bb7c4`, superseded by the integrated implementation.
- `docs/verification/P0.3.md`: integrated P0.3 workspace, supervisor, cancellation and reconciliation evidence.
- `docs/verification/P0.3-audit.md`: post-audit hardening evidence, including the bounded SQLITE_BUSY retry.
- `docs/verification/P0.3-integration.md`: merge, final verification and CI evidence for the integrated artifact.
- `docs/verification/P0.4-claude-host.md`: P0.4 Claude Code adapter, initial stub conformance and observed limits.
- `docs/verification/P0.4-hardening.md`: adversarial-review hardening of the Claude adapter, event pump, identity and probe, with deterministic regression evidence and remaining limits.
- `.github/workflows/check.yml`: invokes the common `scripts/check.sh` entry point.
- `docs/ai-usage/`: provenance and unverified risks.

The v0.6 document revision did not establish provider support. P0.3 adds local
fixture evidence only; neither record covers external provider integration or
improvement over direct agent execution.

## Next step

P0.4 now has a hardened, stub-tested streamed Host port, shared conformance
suite and Claude Code adapter. Before wiring it into missions: add a
redaction/size policy for emitted payloads and a bounded/spooled delivery or
persistence path, define durable observation/identity persistence, and require
explicit isolation for native execution. Then wire the fake/stub path into
mission attempts and workspace supervision, run an explicit opt-in live smoke
(never part of checks), add resume conformance, and add the Codex adapter
against the same suite. P0.5 enforces policy and independent verification; P0.6
exercises the first mixed-mode mission. Retain the full capability vision and
claim only observed guarantees.
