# 7codagents-orch

Deterministic & Programmable swe/coding agents orchestration layer ( opinionated ). The product
direction, requirements and architecture are in [`docs/`](docs/); the working
agreement is [`AGENTS.md`](AGENTS.md). Start with increment B (managed feature
mission); this repository currently contains P0.1–P0.3.

**Status:** P0.3. Missions, tasks and events are persisted in SQLite with
optimistic transitions and DAG validation. A mission can run a local command
synchronously in a disposable Git copy of a source tree, with timeout and
signal cancellation of the process group, attempt history and reconciliation
of a disappeared worker. No real Claude/Codex adapter and no sandbox are
implemented; the workspace is file coordination, not isolation, and a clean
worker exit moves the mission to `Verifying` without verifying its output.
Nothing here demonstrates a completed, independently verified mission or an
improvement over direct agent execution.

What the foundation contains, which decisions are settled and which are
deliberately open: [`docs/socle.md`](docs/socle.md).

## Layout

```text
cmd/orch/                 CLI entry point
internal/cli/             command dispatch, JSON envelope, exit codes
internal/mission/         lifecycle states, transitions, goal and DAG rules
internal/workspace/       disposable Git copy: validate, copy, baseline, safe remove
internal/execution/       synchronous supervisor: streams, timeout, cancel, /proc identity
internal/store/           durable state port and attempt/outcome types
internal/store/sqlite/    SQLite adapter (pure-Go driver, ADR-001), schema v3
internal/host/            host port and normalized events
internal/host/fake/       deterministic fake host (success/failure/crash/timeout)
schemas/                  versioned JSON contracts (mission, event, receipt)
scripts/                  bootstrap, verification, AI index and shared Bash conventions
tests/fixtures/feature-repo/  deterministic feature with acceptance + regression checks
tests/mission-smoke.sh    independent P0.2 acceptance through the CLI
tests/run-smoke.sh        independent P0.3 acceptance: workspace, supervisor, cancel, reconcile
docs/                     PRD, SRS, system design, architecture, investigation
docs/verification/        increment evidence records
docs/ai-usage/            one AI-use record per file, indexed into AI_USAGE.md
agents/ skills/ workflows/ policies/ contracts/ ontology/ hooks/ adapters/ profiles/ evals/
                          reserved responsibility map: README only, no code yet
.github/workflows/        CI running scripts/check.sh on push and pull request
```

Reserved directories state their purpose and status in a README and stay empty
of code until a slice needs them (AGENTS.md: do not scaffold unused modules).
Contributions follow [`CONTRIBUTING.md`](CONTRIBUTING.md); report vulnerabilities
per [`SECURITY.md`](SECURITY.md).

## Commands

```bash
./scripts/bootstrap.sh      # preflight toolchain and build var/bin/orch
./scripts/check.sh          # gofmt, vet, race tests, build, doctor, shell syntax, fixtures
./var/bin/orch version
./var/bin/orch doctor
./var/bin/orch host list
./var/bin/orch host simulate --mission M-001 --assignment A-001 --scenario success

# mission state (writes .orch/state.db; override with --db PATH or ORCH_DB)
./var/bin/orch mission create --id M-001 --goal "ship the greeting" \
  --criterion "C-1:acceptance passes"
./var/bin/orch mission transition --id M-001 --to Ready --expect 1
./var/bin/orch mission task add --id M-001 --task T-0
./var/bin/orch mission task add --id M-001 --task T-1 --needs T-0=greeting.txt
./var/bin/orch mission dag --id M-001
./var/bin/orch mission events --id M-001

# run a worker in a disposable copy of a source tree (kept afterwards)
./var/bin/orch mission run --id M-001 --source tests/fixtures/feature-repo \
  --workspace /tmp/orch-M-001 --timeout 30s -- sh -c './tests/acceptance.sh'
./var/bin/orch mission attempts --id M-001
./var/bin/orch mission attempts --active
./var/bin/orch mission reconcile --id M-001 --attempt 1
```

By default commands print a minimal human text rendering on stdout. Add
`--json` before the command for the machine envelope:

```json
{"schema_version":"1","ok":true,"result":{}}
```

In JSON mode stdout is one envelope and diagnostics go to stderr; in human
mode diagnostics go to stderr and a failure that recorded a result (for example
a failed run or a reconciled lost attempt) still prints that result on stdout.
Unexpected trailing arguments are usage errors, including `version --json`
(the global `--json` goes before the command). Exit codes: `0` success,
`1` operation failed, `2` invalid usage/config, `3` blocked/approval required,
an active attempt refusing a generic transition, worker cancelled or
reconciliation refused while alive, `4` unsupported capability, `5`
inconsistent/uncertain state, stale revision, unverifiable liveness or an
attempt declared lost. A simulated fake-host scenario still exits `0` because
the simulation succeeded; the run outcome is reported separately.

`mission run` exits `0` on a clean worker exit (`Verifying`), `1` on
`failed`/`timed_out`/`signaled`, and `3` when cancelled by SIGINT/SIGTERM
(`Cancelled`). `mission reconcile` exits `3` if the recorded worker is alive,
`5` without writing if liveness is unknown (`attempt_unverifiable`) and
`--force` was not given, and `5` after it marks the attempt `lost` and the
mission `Interrupted`.

## Fake host scenarios

`success`, `failure`, `crash`, `timeout`. The adapter reports `resume` as
`unsupported` and returns a typed error, rather than pretending a safe resume.
Timestamps and sequences are deterministic, so tests compare exact values.
The fake host executes nothing: it returns normalized events only. After the
`host simulate` flags, `--` may introduce a simulated argv (recorded in
`run.started`, never executed); stray arguments or unknown flags are usage
errors.

## Fixture repository

`tests/fixtures/feature-repo` is a small Bash feature (`greet.sh`) with
prewritten acceptance checks (`tests/acceptance.sh`) and an unrelated
regression check (`tests/regression.sh`). `mission run` copies and
`git init`s a disposable instance when given it as `--source`; the copy is
kept after every recorded outcome for inspection and is removed manually. A
fresh copy is removed only when preparation or `BeginRun` fails before an
attempt is recorded.

## Mission state

States and accepted edges follow `docs/03-System-Design.md`:
`Draft → Ready → Running → {WaitingApproval, Verifying, Interrupted, Blocked,
Failed, Cancelled}`, with the documented returns. Entering `Interrupted`,
`Blocked`, `Failed` or `Cancelled` requires `--reason`. A transition and its
`mission.transitioned` event commit together; `--expect` is an optimistic
revision check and a stale write exits `5` without touching state or journal.
Task dependencies must form a DAG, validated when a task is added and by
`mission dag`. While an attempt is active, a generic transition is refused
without writing (`attempt_active`, exit `3`); only run completion or
reconciliation may close that attempt.

## Workspace, supervision and reconciliation

`mission run --id ID --source SRC --workspace DEST [--timeout D] -- ARGV...`
accepts a mission in `Ready` or `Verifying` and an explicit destination that
does not exist. It copies `SRC` to `DEST`, initialises a Git baseline commit,
prepares `DEST/.orch/`, moves the mission to `Running`, opens the next attempt
(`run_id`, `attempt`), and runs the command synchronously in `DEST` with its
stdout/stderr captured under `DEST/.orch/`. The copy is file coordination,
**not a sandbox**. Once an attempt is recorded, the workspace is kept after
every outcome; if preparation or `BeginRun` fails, the fresh copy is removed
and no attempt is recorded. A clean exit moves the mission to `Verifying` (a
state, not a pass); failure, timeout and signals move it to `Failed`;
SIGINT/SIGTERM cancellation moves it to `Cancelled`. Timeout and cancellation
send SIGTERM to the worker's process group and the direct child, wait the
grace period, then SIGKILL, and kill stragglers left in the group. The attempt
records the worker's PID and its `boot_id:starttime` identity from `/proc`; a
missing, mismatched or zombie process is considered dead, while unreadable
process state is unknown.

`mission attempts --id ID` lists the mission's attempts; `--active` lists
open attempts across missions. `mission reconcile --id ID --attempt N` checks
recorded liveness: a live process is always refused without writing
(`attempt_alive`, exit `3`), even with `--force`; a dead process is marked
`lost`, moves the mission to `Interrupted`, emits `run.reconciled` with
`run_id`, `attempt`, `liveness` and `forced`, and exits `5`; unknown liveness
(including an unrecorded PID) is refused without writing (`attempt_unverifiable`,
exit `5`) unless `--force` is passed, which still refuses a live process. The
journal carries `run.started`, `run.terminated` and `run.reconciled`; schema v3
adds attempt integrity constraints and one active attempt per mission, and
migrates v1 and v2 databases in place.

## Non-goals in this increment

- No real Claude/Codex host adapter, conformance run or token/cost accounting
  (P0.4), and no policy engine.
- No verification of the worker's output, approval gate or independent
  verifier receipts; `Verifying` is a state, not a pass (P0.5).
- No sandbox claim: workspaces are Git copies for file coordination and do not
  isolate processes, network or credentials.
- No automatic workspace deletion after a recorded outcome and no cleanup
  command; keeping the copy preserves the trace. Only a copy whose setup failed
  before an attempt existed is removed.
- No parallel tasks, publication, push, merge or deployment.

## AI use and provenance

Material AI assistance is disclosed per [`AI_USAGE.md`](AI_USAGE.md): level 1
in the pull request, or level 2 as a dated record under
[`docs/ai-usage/`](docs/ai-usage/). `scripts/ai-usage.sh` regenerates the record
index and `scripts/check.sh` fails when it is stale. AI output is an untrusted
proposal: only observed commands and evidence support a claim. Records cover
the foundation, P0.1–P0.3 and the P0.3 audit hardening.

## License

Project license is undecided (ADR-006). No upstream code has been copied; the
documentation package is the owner's own material. Resolve licensing before
reusing external code or publishing.
