# Managed integration checks · 29 December 2026

The initial local candidate was `53cf4c4` on top of `5f4265a`.
The initial paired runtime adapter was `7orchbridge` at `8e3ee7d`.
These are local checks on Linux amd64 with Go 1.26.12.
The [plan](../goals/2026-12-29-p1-p7.md#recommended-order-and-exit-checks)
defines the exit checks. Coverage below is limited to the stated scenarios.

## Native checkpoint

On 29 December, both clients completed the [three-turn release test](../../tests/managed-native.sh)
on controller revision `85376f959023`. Each launch supplied two random
labels. Separate controller invocations requested one label at a time
without repeating it. The test compared each file with the expected
bytes, checked the pinned verification script and required a READY receipt.

| Client | Launch and two resumes in nUSD | Total USD | Decision |
| --- | --- | --- | --- |
| Claude Code | 24502300, 31592801, 39315400 | 0.095410101 reported | READY |
| Codex | 1391800, 2435480, 3499700 | 0.007326980 estimated | READY |

A read-only SQLite audit joined `attempts` and `native_turns` by mission
and attempt. Each client retained one nonempty native session across
generations 0–2, three distinct operations and three process IDs. Each
attempt exited zero with one start, result and termination. Each 1 USD
reservation settled with zero held. Per-turn charges matched the budget
reports against 5 USD per provider. Both databases passed integrity and
foreign key checks. Each recorded one completed verification and one
passing criterion. Codex estimates are not billing caps.

To repeat with separate authorization, set `ORCH_BIN` to an absolute
binary path and `ORCH_TRIAL_ROOT` to a fresh private path below /tmp per
client. Use a trusted isolated profile with Git, Bash, jq and OpenSSL.
Run `tests/managed-native.sh CLIENT ACTION` separately for each action
in order (`prepare`, `1`, `2`, `3`, `verify`). CLIENT is `claude-code` or
`codex`. Only set `ORCH_EVAL_CONFIRM=YES` for authorized paid turns.
After an interruption, inspect the ledger and intent before proceeding.
Keep keys, labels, raw logs and session identifiers private.

This tests clean process restarts. It does not measure savings or
establish recovery after a host failure. See the [revision index](revisions.csv)
for earlier evidence.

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

## Native redirects and checkpoint ownership · FR02, FR24

The [operator procedure](../CLI.md#redirecting-a-native-mission) queues
a reviewed instruction for the next native turn. The tests below used
disposable SQLite databases, synthetic usage and offline host fixtures.
No native provider account or paid inference was used.

| Revision | Observed failure and staged verification |
| --- | --- |
| `91a3dba` | The first store prototype let verification proceed and accepted an unrelated local attempt. `TestNativeRedirect` now checks the pending guard, two competing writers, reopen, changed bytes, withdrawal, replacement, a refused reservation, atomic admission and duplicate prevention. |
| `3b95d4d` | The CLI initially rejected the subcommand. `TestMissionRedirect` queues from another connection during a scripted Claude turn. Missing ID and modified file both fail before a second host call. Exact bytes reach one resume. |
| `75676be` | `TestStageOwnsSnapshotUntilFinish` reproduced the controller clearing the exported Codex transcript before finalization rewrote the checkpoint. The lease now owns its staged bytes and clears them on close. Recovery and checkpoint race tests passed. |
| `933ba71` | `TestCodexCompiledRedirect` first rejected the preview flag and then exposed the lost transcript in all three formats. Fresh scripted Codex instances now restore the previous transcript for Markdown, JSON and TOON. A raw copy of the same rendering cannot replace a reviewed context. |
| `39d2722` | The real Go Codex adapter with a local subprocess fixture rejected a restored transcript on `3b95d4d` with invalid spec. The direct and two-phase checkpoint paths now both resume successfully. |

Reproduce the focused checks from the repository root with test files
under the normal Linux `/tmp` boundary.

```bash
go test -race -count=1 ./internal/store/sqlite ./internal/cli ./internal/continuity ./internal/host/codex \
  -run 'TestNativeRedirect|TestMissionRedirect|TestCodexCompiledRedirect|TestStageOwnsSnapshotUntilFinish|TestPersistRollout'
```

A disposable v15 database created by the `49edc18` executable held a
15 nUSD series with one completed occurrence. The v16 candidate returned
byte-identical workflow events, 10 held and 5 remaining. SQLite reported
user version 16, zero redirect rows, no foreign key violations and a
successful integrity check. The old binary rejected the upgrade.

A redirect is local operator intent. A pending row provides no authority
to execute, replace a running provider's input or retry an uncertain
operation. Admission records the successor reservation. It does not prove
that the provider read the instruction. Previously overwritten transcripts
cannot be reconstructed from a cleared checkpoint.

On `d5a1b2b`, the human history that previously printed a Go map
showed state, predecessor and admitted successor. Both output modes
passed the focused CLI race checks. The first root run at `39d2722`
found a separate timing assumption in `TestDeadlineTerminatesRun`.
The 250 ms timeout sent SIGTERM before the stub announced a session.
The adapter correctly reported a timeout. The test expected SIGKILL
even before the stub had installed its signal handler. At `f375fb4`
five race-enabled repetitions of the deadline and process-group tests
passed. After session startup the tests still require SIGKILL.

## Offline bridge recheck on schema v16

The first archive build needed `GOFLAGS=-buildvcs=false` outside a Git
checkout. With the existing local bridge executable, `d5a1b2b` received
a verified 12,033-byte JPEG and a separate native cancellation receipt.
That executable rejected the newer route diagnostic. To avoid depending
on its provenance, we rebuilt the bridge from an archive of `10d6acd`
with `make build`. Its authenticated `local-text-routes` diagnostic
returned `global_text_routes_match=false`. This only establishes that the
two global text routes did not both match the expected loopback profile.
It does not identify a provider or establish its price.

We ran [the pairing procedure](../CLI.md#agent-zero-browser-capture)
on archives of orchestrator `f375fb4` and bridge `10d6acd`, using the
rebuilt executable and SDK on the same network-disabled instance.
The first capture yielded no JPEG after 56.93 s. Its cause remains
undetermined. Cancellation passed separately in 29.32 s. A fresh test
with new operation IDs and unchanged timeouts passed in 44.97 s.

- Capture took 19.22 s and verified 11,955 bytes against SHA-256
  `e03843678cbaae8d2bd6727923f081d74f46a1882bf5445868db130fc17f8ec2`.
  The broker rejected a different input and a replay.
- Cancellation took 17.79 s. Agent Zero acknowledged the stop, no JPEG
  appeared for that request and the controller kept its reservation.
- The stdio and mixed fixture tests passed. The pair skipped host
  registration, which runs separately in the root suite. No model
  received a delegated message.

## Root verification on schema v16

The six-option root run passed from the clean archive of `f375fb4`,
tree `d1bea9ea5d779baf4892ca3b15610f486adf9118`. It covered the
race suite, isolation and browser checks, offline client registration,
MCP relay, delivery and two Docker peers on the same host. The host
registration test uses disposable profiles and a reference provider.
It does not establish model-selected use of Agent Zero.

## Remote next-turn redirects · FR02, FR24

The [operator procedure](../CLI.md#authorizing-a-remote-redirect) uses a
dedicated grant. The receiver derives the instruction from its own
reviewed fragment. Using the next position in the existing v16 history
lets both local and remote decisions compete for the same slot. A new
operation ID prevents applying a plan to an unrelated native turn.
The model requires a single authoritative mission database. Independent
writable clones of a database do not coordinate.

| Revision | Failure observed before implementation | Verification |
| --- | --- | --- |
| `9f048d8` | The store had no plan or application method. | Two independent SQLite handles agreed on one ID. Reopening, withdrawing, replacing and repeating the first request preserved its original slot. A foreign operation and future cursor failed. |
| `80be2c4` | The delivery configuration lacked redirect support and the first fixture extraction dropped two certificate pin variables. | Loopback mutual TLS rejected a workflow grant, changed instruction, cancellation and revoked scope. Restoring the pin variables retained the existing channel tests. |
| `6adf504` | The CLI rejected `--plan`. | A scripted Claude adapter received one resume. A test store committed a request and suppressed its first receipt. The caller reported an unconfirmed outcome and did not open its own database. The original ID survived retransmission and identified the admitted successor. |

On an archive of `6adf504` we ran the following checks successfully.

```bash
export GOFLAGS=-buildvcs=false
go vet ./...
go build -o var/bin/orch ./cmd/orch
tests/delivery-smoke.sh
go test -race -count=3 ./internal/delivery ./internal/cli ./internal/store/sqlite \
  -run 'TestRemoteRedirect|TestMissionRedirect|TestChannel|TestNativeRedirect|TestWorkflowDelivery'
```

A separate process experiment used the same revision, disposable
certificates from the delivery fixture and a synthetic running Codex
attempt created through the Go store. Separate CLI processes planned
and sent a context digest, stopped and restarted the receiver, then
retried with the original grant. The JSON receipts compared byte for
byte. After local withdrawal the same request returned ID 1 in state
`withdrawn`. History contained one row and the operator database path
did not exist. The digest was synthetic. This exercise did not launch a
model, use separate physical hosts or interrupt a running provider.
The previous six-option root run applies to `f375fb4` only.

## Skill discovery, self-reporting and criterion evidence · SK10, FR32

The [feedback guide](../CLI.md#mission-skill-feedback) distinguishes
catalogue selection, optional host claims and artifact checks. No provider
account, live model, invoice or paid call was involved.

| Revision | Observed failure | Staged verification |
| --- | --- | --- |
| `305d440` | The discovery API was missing and feedback had no reason without a catalogue. | Ranking, missing IDs, unmatched entries, the ranking limit and the no-catalogue case have distinct outcomes. Preview and launch carry discovery separately from prompt bytes. |
| `931e1d7` | The preview rejected `--skill-reports`. | The report matcher rejects a different host, stream, mission, attempt, instruction version or byte count. Repetitions are stable and contradictory claims remain unresolved. Revocation hides the claim and its event ID. |
| `3a2e25d` | A selected version had no SkillObservation node. | The CLI and graph tests cover fresh failures, workspace drift, a newer receipt and revoked access. A report of skipped use can coexist with a successful check. |
| `35771d5` | A plain JSON history supplied an estimate for a reporting prompt. A 90 nUSD billed resume also leaked into plain summary history. | SQLite filters the extra input before the row cap. The compiler separates matching review-file modes. Tests cover both estimated and billed samples. |

An instrumented copy of the CLI test on the graph revision wrote the
five complete Turtle snapshots for loaded, failed, stale, verified
and source-revoked cases to a disposable directory. All conformed to
the [shapes](../../ontology/context-shapes.ttl) under pySHACL 0.40.2.
Removing the checkedBy edge from the verified graph produced a violation.
On `35771d5`, a separate CLI process experiment used fixed Bash protocol
fixtures with empty provider state under Bubblewrap. Both native Go
adapters handled JSON, Markdown and TOON. All six complete projections
passed the same offline validation. The fixtures created a file that
the pinned check required. There is no inference about causal use.

The six-option root command passed on `35771d5`, tree
`27ab5fcace73a276f9a31d233cdc14821425a2f2`, including MCP registration
and Docker delivery. The additional [adapter regression](../../internal/cli/skill_adapters_test.go)
failed on `305d440` because the flag was absent. On `6d1d98a` its
six race-enabled cases passed in 6.49 s. This test uses explicit local
executables under /var/tmp and needs executable permissions there.
The command below also exercises the related store and graph checks.

```bash
ORCH_VERIFY_ISOLATION=1 go test -race -count=1 ./internal/cli ./internal/knowledge ./internal/contextpack ./internal/store/sqlite \
  -run 'Skill|TestEconomy|TestSettleNative|TestKnowledgeGraph'
```

## Approved Git edits and compatibility

The [edit contract](../CLI.md#deletions-and-executable-modes) landed in
`4f711c0`. Its test first failed to compile without the decoder. The
integration test then exposed a supplied commit that silently removed
the executable bit under an ordinary content approval. `5e496cb` rejects
that change and checks explicit edits against both Git trees.

Before `ec4a9c9`, the terminal preview printed an unlabeled structure.
`TestBatchMissionEdits` exercises two parallel producers and a dependent
task, checks the executable, empty file and deletion, rejects stale
workspace evidence and verifies that rollback restores the base tree
with all three worker commits in history. Seven malformed plans reached
domain validation (exit 3) before `d872d7f` rejected them at parsing
(exit 2). On an archive of that revision, vet and three runs passed.

```bash
go vet ./...
ORCH_VERIFY_ISOLATION=1 go test -race -count=3 ./internal/policy ./internal/integration ./internal/cli \
  -run 'Policy|StrictProfile|Integration|Integrate|EditContract|BatchMission|HumanRenderings'
```

In a disposable repository the previous binary and `d872d7f` produced
byte-identical JSON previews for a mixed-case version 1 plan with two
sibling commits. The prior binary applied the plan. The new one verified
and rolled it back. Status reported `rolled_back`, the base tree matched,
the merge remained an ancestor and the checkout stayed clean.

## Distributed result review and interrupted runs

On `a977581`, `TestReviewDerivation` accepted inconsistent intermediate
results in successful and failed runs, a repeated provider operation,
an impossible assertion and a changed value after browser capture. The
first fix rejected valid operations too. The positive controls and the
negative cases passed on `b29129b`. The [review rules](../CLI.md#review-and-recovery)
describe when deterministic recomputation resumes after an opaque result.

On `b29129b`, stopping before step one serialized a null step list and
reviewing an interrupted prefix returned `verification_required`.
The receiver also accepted a missing step list that would serialize as
null in SQLite. On `e418a4b`, `TestReviewInterrupted` reopened the
scheduler database, refused successful review, retained 7 of 10 nUSD and
recorded the interruptions as unverified. It rejected a wrong prefix
and a complete result labeled interrupted. `TestInterruptedLeaseReport`
sent the same explicit empty list twice over loopback mTLS and checked
the stored bytes. The cancellation and partial-prefix cases exercise
the report format and review independently of lease expiry.

```bash
ORCH_VERIFY_ISOLATION=1 go test -race -count=1 ./internal/provider ./internal/workflow ./internal/cli ./internal/delivery \
  -run 'TestReview|TestWorkflow|TestSchedule|TestProvider|TestChannel|TestInterruptedLeaseReport'
```

On tree `1f058163ca86e40b8cc1b953afc0f614a6153977`, build and vet
passed. The static CLI passed [TestDistributedPeers](../../tests/distributed-smoke.sh)
in 37.51 s. Two Docker Compose services on one physical host exercised
a remote two-occurrence series. Each replacement succeeded and its
subsequent assertion failed. Neither report could be reviewed as a
success. After both services were replaced, a second claim was refused
with 5 nUSD left against a 10 nUSD reservation. Recording a 5 nUSD
fixture charge enabled the next claim. Both unverified receipts went
from scheduler to worker. Replacing the receiver and sending again
yielded identical acknowledgements and the original report digests.
The earlier successful series exercises the reverse direction. The
amounts are test data. No model or separate physical host participated.

## Docker workflow provider

The new lifecycle tests first failed to compile without the backend.
The first live container rejected a timeout argument formatted as
`30ns`. With an integer seconds argument, `e2e19b8` passed the staged
race tests. The fixture checked effective UID, capabilities, environment,
loopback-only interfaces, socket absence, a refused write, memory and
PID ceilings, binary input, nonzero exit and cancellation. A detached
container waiting for input exited 137 after its internal deadline.
Cleanup refused the wrong operation and a live container, then removed
the matching stopped one.

The provider test initially lacked `NewDocker`. At `9dbc43f` the same
reference script passed both operations in Docker. Short, wrong, excessive
and nonzero-exit results were rejected. The CLI initially rejected
`--provider-backend`. At `7381e38` the scheduler refused a local-only
policy and backend substitution. The two-step Docker job reached verified
with 7 of 10 fixture nUSD held. A duplicate dispatch was refused.

```bash
ORCH_VERIFY_DOCKER=1 ORCH_VERIFY_ISOLATION=1 go test -race -count=1 \
  ./internal/execution ./internal/provider ./internal/cli \
  -run 'TestDocker|TestProvider|TestWorkflow|TestSchedule|TestReview'
```

This requires the [pinned local image and engine](../CLI.md#docker-provider-execution).
The tests used Linux amd64, Go 1.26.12, Docker with cgroup v2 and no
host binds. A detached deadline test does not establish host reboot
recovery or automatic reconciliation of a lost daemon response.

The clean archive of `7381e38`, tree
`c93d21949543406d3d3e381c0314c2f3a459f05f`, passed the common check
including the new opt-in tests, local browser, MCP registration, mTLS
delivery and Docker Compose peers. No models were called by this check.

```bash
ORCH_VERIFY_DOCKER=1 ORCH_VERIFY_BROWSER=1 ORCH_VERIFY_ISOLATION=1 \
  ORCH_VERIFY_MCP=1 ORCH_VERIFY_HOST_MCP=1 ORCH_VERIFY_DELIVERY=1 \
  ORCH_VERIFY_DISTRIBUTED=1 scripts/check.sh
```

## Go graph boundaries

`TestGraphNestedModule` initially accepted a package beneath a second
module from both an explicit package path and a transitive directory
of an import. The graph now rejects both paths and accepts the nested
module when selected as the root. Run `go test ./internal/contextpack -run TestGraph`.

`go test ./internal/cli -run '^TestEnrichedContext$'` initially returned
exit code 0 and one host call after only a dependency directive changed.
The same launch now returns blocked with zero calls. A new preview has a
different digest without the dependency text. Restoring the original
manifest permits the original reviewed launch.

## Rollback during batch verification

The regression in `TestBatchMission/rollback_during_evidence_refresh`
rolls back the applied integration at the second SQLite open, after
isolated acceptance. Initially the command returned a receipt while
status already reported rolled_back. Verification now samples the Git tip
after refreshing batch evidence and returns blocked with no receipt.
The receipt remains a point-in-time observation. Recheck at consumption.

```bash
ORCH_VERIFY_ISOLATION=1 go test -race -count=1 ./internal/integration ./internal/cli -run '^Test(Integrate|BatchMission.*|Integration.*)$'
```

## Overlapping result delivery

`TestDeliveryRevokedDuringAck` holds the first response after SQLite
storage, removes the sender grant and exercises an identical and a
conflicting retry through a separate grant file. Initially the first
sender accepted a digest after revocation. It now reports unconfirmed
delivery. Only the identical authorized replay receives a digest and
the original inbox bytes stay intact. Run
`go test -race ./internal/delivery -run TestDeliveryRevokedDuringAck`.

## Operator revocation during a response

`TestControlRevokedDuringReply` removes the operator grant after a real
dispatch read. The fixture now replaces the server grant by rename to
avoid a partial read during startup. Before the fix both status and
cancel returned state to the revoked operator. Status is now refused,
and cancellation is unconfirmed. A fresh authorized status request
observes scheduled and cancelled respectively.
