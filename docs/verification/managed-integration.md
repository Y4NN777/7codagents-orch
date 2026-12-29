# Managed integration checks · 29 December 2026

The initial local candidate was `53cf4c4` on top of `5f4265a`.
The initial paired runtime adapter was `7orchbridge` at `8e3ee7d`.
These are local checks on Linux amd64 with Go 1.26.12.
The [plan](../goals/2026-12-29-p1-p7.md#recommended-order-and-exit-checks)
defines the exit checks. Coverage below is limited to the stated scenarios.

## What was exercised

| Area | Evidence | Limit |
| --- | --- | --- |
| Native continuity | [Controller crash](../../internal/cli/recovery_process_test.go), [settlement boundary](../../internal/cli/recover_stage_test.go) and [resume](../../internal/cli/durable_test.go) tests use real local processes or injected adapters. | Re-run failure boundaries with authorized live providers. |
| Cost feedback | [Four scripted missions](../../internal/cli/billing_learning_test.go) reverse the provisional format ranking after operator settlement. [Historical replay](adaptive-context.md) compares three formats per stage without new spending. | The [transfer replay](adaptive-context.md#transfer-to-a-different-workload) withholds a second workload. Prospective savings remain unproven. Final invoice attribution is manual. |
| Memory and skills | [Summary resume](../../internal/cli/summary_test.go), [skill feedback](../../internal/cli/feedback_test.go) and [consolidation](../../internal/skill/consolidate_test.go) exercise stale inputs, source withdrawal, matched promotion, archive and restoration. | Extracts come from authorized notes. Template tests cannot establish model reliance on an instruction. |
| Integration | [Batch mission](../../internal/cli/batch_test.go) and [interrupted publication](../../internal/cli/integration_test.go) check approved outputs, acceptance and rollback. | One task can emit a bundle of up to 64 files. The isolated Git reference is not a shared release branch. |
| MCP | [Client registration](../../cmd/orch-mcp/registration_test.go) checks the installed Claude Code and Codex clients in temporary offline homes. [Mixed operation](../../cmd/orch-mcp/mixed_test.go) uses a fixture. | No model-selected invocation or paid delegation. |
| Supervision | [Loopback](../../tests/delivery-smoke.sh) and [two peers](../../tests/distributed-smoke.sh) check mTLS, lease reports, recurring triggers, authority changes, outage, retries and duplicate acknowledgements. | One physical host. Neither SSH nor an arbitrary remote command interface was exercised. |

## Reproduction

Run on a disposable checkout with the prerequisites in the
[CLI guide](../CLI.md#offline-client-registration). The distributed test
needs Docker Compose and the local Debian image. On this host Compose
was 2.40.3 and the image ID was
`sha256:8fc23199a66929a35c183c2592c022cd5a99f07fd512fc0e1b9cee4b7329fe2c`.

```bash
ORCH_VERIFY_BROWSER=1 ORCH_VERIFY_ISOLATION=1 ORCH_VERIFY_MCP=1 \
  ORCH_VERIFY_HOST_MCP=1 ORCH_VERIFY_DELIVERY=1 ORCH_VERIFY_DISTRIBUTED=1 \
  scripts/check.sh
```

The root verification archive excluded VCS metadata and used a temporary
home, cached modules, `GOFLAGS=-buildvcs=false` and `GOMAXPROCS=3`.
The optional bridge checks run separately. Follow the
[offline capture procedure](../CLI.md#agent-zero-browser-capture).

## Observations

The summary test originally rejected the new flag. In the injected
Claude resume, a long synthetic routing note yielded the following exact
UTF-8 message sizes on the first successful verbose run. Timestamps may
affect lengths. Required notes kept the complete tail. A small budget
and a deleted note both blocked the request.

| Rendering | Whole note | Summary |
| --- | ---: | ---: |
| Markdown | 2203 | 941 |
| JSON | 2280 | 1018 |
| TOON | 2265 | 1003 |

A first client test mistook the existence of scheduled rows for tool use.
The corrected assertion verifies both slots are scheduled with a full
balance. Codex reported unavailable helper aliases in its temporary
home and still listed the expected tools. The distributed experiment
initially expected the same error for a denied action and a missing peer.
The committed test requires `delivery_refused` for the former and
`delivery_unconfirmed` for the latter. The preliminary prototype was
excluded from the Go and Bash delivery.

## Agent Zero pair

The bridge passed `make check` at `8e3ee7d`. The native runs used a
freshly built bridge binary from that revision, plugin 0.4.0 and the
dedicated instance with Docker network mode `none`, no published ports
and image `agent0ai/agent-zero@sha256:28a9a19e3168d44d53c78fb1a6c7cf086c9e7d6d621d906660d5ec1170d065c1`.

| Check | Observed evidence |
| --- | --- |
| Provider module, `go test -race -count=1 -v ./...` | TestLiveCapture passed in 34.02 s. The receipt matched the 12,144-byte file, SHA-256 `d4b2cac39b9e153778298e3bb9606c8f5fb06def9d913d88e0765fe465c307c2`. |
| `cmd/orch-mcp/with-bridge.sh` | TestNativeMCP passed in 27.98 s. The isolated client verified 12,173 bytes, SHA-256 `021eb4158b0a264f01a5a5fab96918974aedf74d495ab1670682032831cde071`. Changed inputs and repeat calls were denied. |
| Cancellation | TestNativeMCPCancel passed in 29.49 s. Native cancellation was acknowledged, no artifact appeared and the reservation remained held. |
| Mixed operation | TestMixedAgentZero passed with fixture responses. The optional bridge suite skipped TestHostRegistration, which has its own opt-in in the root suite. |

Each capture used its own label. The receipt check compares the digest
of each local artifact to its own result. These checks ran no paid models.

The root command above returned `check: PASSED` for tree
`34950ee29c122b4bfa9a9bed78c60f3b8807df8b`. The dedicated distributed
test took 17.078 s. A previous archive run included a temporary test
prototype and was excluded after the staged tree changed.

## Multi-file follow-up · b700350

After the root run above, the version 2 batch path gained
[ordered file bundles](../CLI.md#integrating-approved-batch-results).
The initial `TestIntegrate/bundle` failed at preparation. The staged
archive then passed `go build ./...` and the following targeted checks.

```bash
ORCH_VERIFY_ISOLATION=1 go test -race -count=1 ./internal/integration ./internal/cli \
  -run 'TestIntegrate|TestIntegration|TestBatchMission'
```

The two producer tasks wrote separate outputs. A dependent consumer
verified both and emitted one approved bundle. The test checked the
combined contents of two paths, rejected a stale workspace and compared
the rollback tree ID with the base. A separate test exercised binary data,
path order, duplicate JSON keys and noncanonical encodings. Bundles are
limited to 64 regular files and 1 MiB of encoded data per task. Deletions,
executable mode changes and publication to a shared branch are outside
this path.

## Session isolation

Three regressions reproduced before the fixes in the orchestration store.

- Before `372e30c`, project-only observations changed private and shared
  predictions. Missing scope now excludes a launch from learning while
  retaining its cost.
- Before `dbf536f`, ordinary and summarized resumes borrowed each other's
  billing evidence. SQLite and file-backed predictions distinguish them.
- Before `468110c`, a raw turn allowed a private session to resume as
  shared. `TestResumeCannotRelabelMemory` checks denial before reservation
  and reconstructs older mixed history to verify exclusion from summaries
  and economic feedback. Raw turns preserve the earlier scope.

The bridge has a separate boundary. At `78b760a` the SQLite journal
excludes overlapping delegation and capture on one bound session.
At `10d6acd`, ten race-enabled repetitions with two database handles
passed after both intents had been admitted on `5cd046a`. A rejected
intent can be submitted again after confirmed completion. An unknown
outcome keeps that session unavailable. Cross-session sharing is outside
this check.

Orchestrator `468110c` with bridge `78b760a` used the dedicated
network-disabled Agent Zero instance, extension 0.4.0 and image
`agent0ai/agent-zero@sha256:28a9a19e3168d44d53c78fb1a6c7cf086c9e7d6d621d906660d5ec1170d065c1`.
With the bridge binary and generation exported as in the CLI guide,
`go test -race -count=1 -v ./...` inside `providers/agentzero` verified
a 12,018-byte JPEG. The separate `cmd/orch-mcp/with-bridge.sh` run
verified an 11,937-byte JPEG, native cancellation acknowledgement,
retention of the reservation and mixed-mode fixture behavior.
Host registration was skipped in that pair run and is a separate
root check. No model-backed message was sent.

The full root command above passed on tree
`fdfbb3bc054674411b34ddefb77451cee0c3a4fc` (`468110c`) with all six
optional switches enabled, including host registration and distributed
delivery. This was a local archive run.

## Recurring delivery after interruption

On `967b9b7`, `TestReadyDeliverySeparatesUnresolved` reproduced
`delivery_refused` when a reopened SQLite series contained an expired
lease, an active stop request, a cancellation and a scheduled occurrence.
At `a2d9165`, the ready scan classified all four while preserving 20 of
30 synthetic nUSD on hold. Strict and follow modes continued to refuse.
The targeted race tests also covered competing claims and budget limits.

At `ec1d2bd` the staged build passed
`ORCH_VERIFY_ISOLATION=1 tests/delivery-smoke.sh`. A stopped remote
worker was first in the grant. The local result following it reached the
other inbox over mTLS. Recreating the listener and resending returned
identical acknowledgements. The stopped session produced no inbox row
and retained its 10 nUSD reservation.

At `30a2f8d`, the staged static binary passed `TestDistributedPeers` in
43.330 s. With the controller offline and worker recreated, a 15 nUSD
series refused a second 10 nUSD claim. Settling the first occurrence
at 5 nUSD twice across another worker replacement left exactly 10 nUSD
available. After the second tick and duplicate delivery the ledger
contained 5 charged, 10 held and zero remaining. These are fixture
amounts. Both container filesystems used persistent local bind mounts.
This exercise covers process and container loss on one host.

## Resumable workflow state · FR24

The complete root command passed on `3173b02`, before the event journal.
The new tests reproduced three missing capabilities in order. SQLite had
no `dispatch_events` table, an observer's mTLS event request returned
`delivery_refused` and the CLI returned a usage error.

| Revision | Staged archive checks after implementation |
| --- | --- |
| `48f8649` | Build and SQLite race tests covering migration, rollback on refused claims, report replay and lease expiry. |
| `2bdbea8` | Build, mTLS channel race test and rejection of invalid sequences and transitions. |
| `f99ccda` | Build and CLI race tests for cursor bounds, terminal replay, omission of private input and one final JSON envelope. |

A separate experiment used the static v15 candidate and a disposable
database created by the actual `3173b02` binary. After the first tick
of a pair, upgrading preserved 10 nUSD held out of 15. The completed
occurrence had one verified baseline. Cancelling the second produced
sequence 2 after its scheduled baseline. The old executable then refused
v15. Back up the database before upgrading.

The first loopback run failed. A traced retry exceeded socket readiness
time during initial database migration under I/O pressure. A temporary
memory-backed run also exposed an old output file being read before
the background watcher truncated it. The smoke script now initializes
the database before timing listener startup and clears the stream file
before starting the watcher.

For `a56ae06`, `TMPDIR=/dev/shm ORCH_VERIFY_ISOLATION=1 tests/delivery-smoke.sh`
passed using the staged static binary, including live revocation and
cancellation. The separate Docker `TestDistributedPeers` passed in
158.592 s with disk-backed state. After replacement of both peers, the
observer requested events after sequence 1 and received exactly
`leased`, `reported`, `verified` through cursor 4.

A separate local CLI run sent SIGINT to a follower after it printed
`scheduled`. The observer exited with code 3 and kind `interrupted`.
The occurrence remained scheduled with zero held. A subsequent tick
completed while disconnected. Resuming after sequence 1 returned
`reserved` and `verified` through cursor 3. No private input appeared
in the stream or envelope. The scope is workflow lifecycle observation.
Interactive redirection and streaming raw worker output remain open.

An additional root run with `TMPDIR=/dev/shm` failed five native CLI
test groups. The implementation requires checkpoint directories and
restart keys under the worker-hidden `/tmp` mount. A memory-backed
delivery fixture cannot replace verification in that layout.

On disk, the native groups passed on `a56ae06`. The root run exposed
`TestRunExitWinsOverSimultaneousCancellation` returning `cancelled`
with exit code zero after the worker had already been reaped.
At `49edc18` the supervisor checks the original process handle and
allows a bounded wait for the exit result. The complete execution
package passed on the staged archive. The simultaneous cancellation
test and a delayed publication test with exit code 7 also passed
`go test -race -count=100 ./internal/execution -run 'TestObservedExitBeforeWaitPublication|TestRunExitWinsOverSimultaneousCancellation'`.

## Graph identity · FR32

`TestKnowledgeIdentity` first produced two disconnected knowledge nodes
for the same version. At `99f9b03`, one digest-qualified node retains
both the reference and selection edges, with untrusted status. The staged
archive passed build and race checks for the graph, scoped retrieval,
skill feedback and revocation. A short ID resolving to two digests is
refused. This test uses a projection fixture.

## Offline bridge recheck on schema v15

The pairing procedure above ran on orchestrator `49edc18` with bridge
`10d6acd` on the same pinned network-disabled instance. Both the direct
adapter (12,125 bytes) and MCP path (12,015 bytes) verified their JPEG
receipts. Native cancellation, stdio and simulated mixed mode passed.
The pair run skips host registration, which has its own root option.
There was no model-backed delegation.

## Final checks for the workflow event increment

The six-option root command passed on disk at `49edc18`, tree
`ec569a669f17a8145e9f0604a6021ced9964046f`. This includes the
execution regression, graph identity, host registration, isolated
delivery and the Docker pair. The later terminal rendering regression
initially printed a Go map. On `a35cd02`, all CLI tests passed in
131.946 s from the staged archive using the same clean environment
with `ORCH_VERIFY_BROWSER=1 ORCH_VERIFY_ISOLATION=1 go test -race -count=1 ./internal/cli`.
The subsequent documentation changes do not alter the executable.
