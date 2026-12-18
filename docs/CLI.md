# Current CLI reference

These commands exercise the available build on Linux, including trusted local
fixture processes. They do not isolate workers or prove a completed feature
mission. `host probe --adapter claude` only runs `claude --version`; mission
execution still does not call a real coding agent.

## Build and inspect

Requires Go 1.22+, Bash and Git. Initial builds may download the Go modules.

```bash
./scripts/bootstrap.sh
./var/bin/orch version
./var/bin/orch doctor
./var/bin/orch host list
./var/bin/orch host probe --adapter claude
```

Contributors run `./scripts/check.sh` for formatting, vet, race tests, build,
doctor, shell syntax, provenance index, mission and run smoke tests and fixture
checks.

`host list` reports the fake adapter and the Claude Code adapter. A missing
Claude binary or an invalid adapter configuration reports an empty version and
unsupported controls instead of failing the listing. `host probe` defaults to
the fake adapter; `--adapter claude` (or `claude-code`) probes the installed
Claude Code CLI by running only `claude --version` with a minimal probe
environment that excludes launch credentials. Probe is local and free. For the
Claude adapter, `launch` and `event_stream` are `advisory` because only the
version was probed; `stop` is `enforced` for local process-group control;
`resume` is `unsupported`. Invalid environment entries are configuration
errors and report unsupported controls. The Claude adapter is a library
boundary exercised by deterministic stub tests: it is not yet invoked by
`mission run`, has no resume support, does not redact or persist payloads,
does not sandbox the CLI, and has no live-call verification in checks.

## Simulate a host

```bash
./var/bin/orch host simulate --mission M-001 --assignment A-001 --scenario success
```

Available scenarios: `success`, `failure`, `crash`, `timeout`. The fake host
executes no process and returns deterministic observations. Resume is
unsupported. A failing simulated run still exits 0 when the simulation itself
succeeded; inspect the reported run outcome (`exited`, `failed`, `crashed`,
`timeout`, `signaled`, `timed_out` or `cancelled`, depending on the scenario). After the flags, `--` may
introduce a simulated argv, recorded in `run.started` and never executed.
Stray arguments, unknown flags and empty simulated argv are usage errors.

## Store a mission and dependencies

```bash
./var/bin/orch mission create --id M-001 --goal "ship the greeting" \
  --criterion "C-1:acceptance passes"
./var/bin/orch mission transition --id M-001 --to Ready --expect 1
./var/bin/orch mission task add --id M-001 --task T-0
./var/bin/orch mission task add --id M-001 --task T-1 --needs T-0=greeting.txt
./var/bin/orch mission dag --id M-001
./var/bin/orch mission events --id M-001
```

State is stored in `.orch/state.db`; override with `--db PATH` before the
command or with `ORCH_DB`. A transition and its event commit together. A stale
`--expect` revision leaves both state and history unchanged. Entering
`Interrupted`, `Blocked`, `Failed` or `Cancelled` requires `--reason`.
Dependency validation rejects missing prerequisites and cycles; it does not yet
dispatch tasks or verify their outputs. While an attempt is active, a generic
transition is refused without writing (`attempt_active`, exit 3).

## Run a local fixture

The worker is an arbitrary local command run synchronously in a disposable Git
copy of an explicit source tree. It is file coordination, **not a sandbox**:
the worker has the current user's filesystem, network and environment access
(its environment is reduced to `PATH`, `HOME`, `TMPDIR`, `LANG` and `TZ`).
Use trusted sources and commands, and no production credentials.

```bash
./var/bin/orch mission run --id M-LOCAL --source tests/fixtures/feature-repo \
  --workspace /tmp/orch-M-LOCAL --timeout 30s -- \
  sh -c './tests/acceptance.sh && ./tests/regression.sh'
./var/bin/orch mission attempts --id M-LOCAL
./var/bin/orch mission attempts --active
./var/bin/orch mission reconcile --id M-LOCAL --attempt 1
```

`mission run` accepts a mission in `Ready` or `Verifying` and requires
`--id`, `--source`, `--workspace` and an argv after `--`. The destination must
not exist. `--timeout` is optional; zero means no timeout. The copy gets its
own Git baseline, runs in its own process group and captures stdout/stderr
under `<workspace>/.orch/`. Clean exit moves the mission to `Verifying` and
exits 0. Failure, timeout or signal moves it to `Failed` and exits 1; SIGINT
or SIGTERM cancellation moves it to `Cancelled` and exits 3. A workspace is
kept after every recorded attempt; a fresh copy is removed only when setup
fails before an attempt exists.

`mission attempts --id ID` lists one mission's history; `--active` lists open
attempts across missions. `mission reconcile --id ID --attempt N` checks the
recorded `boot_id:starttime` identity from `/proc`. A live worker is refused
with exit 3 and nothing written, even with `--force`. A dead worker is marked
`lost`, the mission moves to `Interrupted`, a `run.reconciled` event is
appended and the command exits 5. Unknown or unrecorded liveness is refused
without writing (`attempt_unverifiable`, exit 5) unless `--force` is passed;
`--force` still never closes a live worker.

Timeout and cancellation send SIGTERM to the process group and direct child,
wait the grace period, then SIGKILL, and clean remaining group members. A
descendant that creates a new session can escape; external effects are never
verified or replayed.

## Machine output

Put `--json` before the command for the versioned envelope:

```json
{"schema_version":"1","ok":true,"result":{}}
```

By default every command prints a minimal human-readable rendering; `--json`
prints one envelope on stdout. Standard diagnostics go to stderr; in human
mode a failure that recorded a result (for example a failed run or a
reconciled lost attempt) still prints that result on stdout before the
diagnostic. Unexpected trailing arguments are usage errors, including
`version --json`. Usage errors create or modify no state.

| Code | Meaning |
|---|---|
| 0 | Command succeeded; inspect the result for mission/run outcome. |
| 1 | Operation failed. |
| 2 | Invalid usage or configuration. |
| 3 | Blocked, cancelled, active-attempt refusal or live-worker refusal. |
| 4 | Unsupported capability. |
| 5 | Inconsistent state, stale revision, unverifiable liveness or lost attempt. |

## Implementation notes

`cmd/orch` is the entry point, `internal/cli` handles command input/output and
human renderers, `internal/mission` defines lifecycle and DAG rules,
`internal/store/sqlite` persists state (schema v3), `internal/host/fake`
provides deterministic host observations, `internal/workspace` validates,
copies and baselines disposable Git workspaces, `internal/execution`
supervises local processes and reads Linux `/proc` identity, and
`internal/host/claude` adapts the Claude Code CLI with the shared conformance
suite in `internal/host/hosttest`. Other platforms
retain the state CLI and report local process identity as unknown; non-Linux
runtime behavior is untested.

The trusted Bash fixture is under `tests/fixtures/feature-repo`; its acceptance
and regression scripts check the fixture feature, not orchestration. See
[`docs/socle.md`](socle.md) for decisions and
[verification records](verification/) for observed results and limitations.
