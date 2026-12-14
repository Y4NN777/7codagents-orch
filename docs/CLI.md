# Current CLI reference

These commands exercise the available build, including trusted local fixture
processes. They do not run a real coding agent or prove a completed feature
mission.

## Build and inspect

Requires Go 1.22+, Bash and Git. Initial builds may download the Go modules.

```bash
./scripts/bootstrap.sh
./var/bin/orch version
./var/bin/orch doctor
./var/bin/orch host list
```

Contributors run `./scripts/check.sh` for formatting, vet, unit tests, build,
doctor, shell syntax, provenance index, CLI smoke and fixture checks.

## Simulate a host

```bash
./var/bin/orch host simulate --mission M-001 --assignment A-001 --scenario success
```

Available scenarios: `success`, `failure`, `crash`, `timeout`. The fake host
executes no process and returns deterministic observations. Resume is
unsupported. A failing simulated run still exits 0 when the simulation itself
succeeded; inspect the reported run outcome.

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
`Interrupted`, `Blocked`, `Failed` or `Cancelled` requires `--reason`. Dependency
validation rejects missing prerequisites and cycles; it does not yet dispatch
tasks or verify their outputs.

## Supervise a trusted local fixture

The local backend requires Linux and explicit `--advisory` consent. It does
not enforce worker filesystem or network isolation. Use trusted inputs in a
disposable environment without production credentials. `--require-isolation`
refuses execution with exit 4. No real coding-agent adapter is involved.

```bash
./var/bin/orch mission create --id M-LOCAL --goal "check the fixture" \
  --criterion "C-1:acceptance and regression pass"
./var/bin/orch mission transition --id M-LOCAL --to Ready --expect 1
./var/bin/orch mission run start --id M-LOCAL --run R-LOCAL \
  --assignment A-LOCAL --expect 2 --source tests/fixtures/feature-repo \
  --advisory --timeout 10s -- /bin/bash -c \
  './tests/acceptance.sh && ./tests/regression.sh'
./var/bin/orch mission run show --id M-LOCAL --run R-LOCAL
```

The source must be an exported snapshot without `.git`, symlinks or special
files, at most 1024 entries, 512 files and 16 MiB. Preparation preserves the source and
creates an independent repository with its input digest and initial revision.
Existing workspace reservations are never overwritten. An interrupted
preparation may leave a reserved directory for inspection.

The executable must be an absolute path. Its environment is minimal; stdout
and stderr go to separate logs capped at 1 MiB each. The deadline defaults to
30 seconds and cannot exceed 24 hours. Only one controller owns a database at
a time. Runtime files live beside the database in `<database>.runtime`.

```bash
./var/bin/orch mission run cancel --id M-LOCAL --run R-LOCAL
./var/bin/orch mission run reconcile --id M-LOCAL --run R-LOCAL
./var/bin/orch mission run reconcile --id M-LOCAL --run R-LOCAL --stop
```

Cancellation records a request; inspect the run later for termination
confirmation. Interrupt/TERM to a live controller also requests cancellation.
After a controller crash, reconcile before doing more work. A live process is
reported as unresolved unless `--stop` is requested with a matching process
identity. A launch with missing identity stays unresolved. No recovery command
replays the executable, and an unresolved attempt blocks a new launch for the
same mission.

This runner supports a direct mission without a task graph. Missions with
declared tasks are refused with exit 4 until dependency-aware dispatch exists;
the local command does not silently skip the graph.

Confirmation covers the recorded process group, identified by boot ID, PID
and process start ticks. It does not prove termination of deliberately
detached descendants or external effects. Deadlines require the controller
to remain alive; this backend is not a hostile-process sandbox. Workspaces
and logs are retained for inspection rather than deleted automatically.

A successful process advances to `Verifying`, never `Succeeded`. Independent
verification receipts and approval policy arrive in a later slice. Failed
execution, timeout and cancellation exit 1 while retaining the observed run
and mission in the result. Unresolved state or a competing controller exits 5.

## Machine output

Put `--json` before the command for the versioned envelope:

```json
{"schema_version":"1","ok":true,"result":{}}
```

stdout carries results; stderr carries diagnostics. Exit codes:

| Code | Meaning |
|---|---|
| 0 | Command succeeded; inspect the result for mission/run outcome. |
| 1 | Operation failed. |
| 2 | Invalid usage or configuration. |
| 3 | Blocked or approval required. |
| 4 | Unsupported capability. |
| 5 | Inconsistent or uncertain state. |

## Implementation notes

`cmd/orch` is the entry point, `internal/cli` handles command input/output,
`internal/mission` defines lifecycle and DAG rules, `internal/store/sqlite`
persists state, `internal/host/fake` provides deterministic host observations,
and `internal/workspace` prepares bounded exported snapshots as independent
Git repositories. `internal/execution` controls local fixture processes and
the SQLite run journal supports reconciliation. This does not provide a
sandbox. Other platforms retain the state CLI and report local execution as
unsupported.

The trusted Bash fixture is under `tests/fixtures/feature-repo`; its acceptance
and regression scripts check the fixture feature, not orchestration. See the
[P0.3 plan](P0.3-PLAN.md) for the next slices and
[verification records](verification/) for observed results and limitations.
