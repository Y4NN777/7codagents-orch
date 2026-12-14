# Current CLI reference

These commands exercise the available build. They do not execute a managed
feature mission or a real coding agent.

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
Git repositories. Workspace preparation is currently a package, not a CLI
command. It does not provide a sandbox.

The trusted Bash fixture is under `tests/fixtures/feature-repo`; its acceptance
and regression scripts check the fixture feature, not orchestration. See the
[P0.3 plan](P0.3-PLAN.md) for the next slices and
[verification records](verification/) for observed results and limitations.
