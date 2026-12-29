# Current CLI reference

Use this guide for the Linux CLI. Start with the [offline example](FIRST-MISSION.md).
Native launch requires explicit opt-in and a verified isolation boundary.
The [restart API](#durable-controller-restart) and native evaluation harness
run in separate controllers. Use [managed native turns](#managed-native-turns)
to resume an existing conversation with a new recorded attempt. See the [implementation
review](implementation.md) for the scope of each path.

## Build and inspect

Requires Go 1.22+, Bash and Git. Initial builds may download the Go modules.

```bash
./scripts/bootstrap.sh
./var/bin/orch version
./var/bin/orch doctor
./var/bin/orch host list
./var/bin/orch host probe --adapter claude
./var/bin/orch host probe --adapter codex
```

Contributors run `./scripts/check.sh` for formatting, vet, race tests, build,
doctor, shell syntax, provenance index, mission and run smoke tests and fixture
checks.

`host list` reports the fake adapter, the Claude Code adapter (`claude-code`)
and the Codex adapter (`codex`). A missing binary or invalid adapter
configuration reports an empty version and unsupported controls instead of
failing the listing. `host probe` defaults to the fake adapter; `--adapter
claude` (or `claude-code`) and `--adapter codex` probe the installed CLI by
running only `--version` with a minimal probe environment that excludes launch
credentials, then probe the configured isolation boundary with a harmless
`true` command. Probe is local and free: it runs no prompt or model call.

The fake adapter reports `launch`, `stop` and `event_stream` as `enforced` and
`resume` as `unsupported` (simulation only). Claude and Codex report `launch`,
`resume` and `event_stream` as `advisory` and `stop` as `enforced` (local
process-group control) only when their isolation boundary probe succeeds. If
the boundary is missing or fails, for example when `bwrap` cannot create its
user namespace, the CLI version may still be reported but all four controls
are `unsupported`; `Start` and `Resume` fail closed with
`host.ErrIsolationUnavailable`. Invalid environment entries, payload policies
or delivery policies are configuration errors and report unsupported controls.

Native launches and resumes require a non-zero future deadline and a verified
bubblewrap-style boundary (bubblewrap from `PATH` by default, or an explicit
`IsolationPath`). The boundary mounts the root read-only, provides fresh
`/proc`, `/dev` and `/tmp`, and bind-mounts the workspace writable; it does
not unshare the network. The Codex adapter additionally requires a disposable
per-run state directory, described below; it is bind-mounted writable next to
the workspace. See the [local boundary and adapter record](verification/P0.4-codex-live.md)
and [earlier VM limits](verification/P0.4-vm-live-attempt.md).

Where the boundary works (such as that VM), `ORCH_VERIFY_ISOLATION=1
./scripts/verify-isolation.sh` reproducibly checks the local `--isolate` path:
it builds `orch`, runs a temporary mission with local worker probes, and
reports workspace read/write success, denied `/etc` and host-project writes,
an invisible host `/tmp` marker, a writable boundary `/tmp`, readable host
root, unchanged network namespace, changed PID namespace, recorded wrapped
argv with the resolved launcher and workspace bind, and absent escape
artifacts. It is opt-in, never run by `scripts/check.sh` or CI, makes no
provider call, and fails closed when the boundary is unavailable. Optional
local `host probe` results for Claude and Codex are printed; `advisory`
controls remain advisory after a smoke test.

The Claude Code and Codex adapters are library boundaries exercised by
deterministic stub tests against the shared conformance suite. `host list`
and `host probe` include a `detail` line when native controls are unavailable,
for example the isolation boundary probe failure with bounded launcher error
text. `mission run --host claude`, `--host claude-code` and `--host codex` are
gated: they require explicit `--native-opt-in`, a positive `--timeout`
deadline, a prompt via `--prompt` or `--prompt-file` (never argv, capped at
64 KiB, kept out of the attempt journal and errors) and a successful local
probe of the isolation boundary before any workspace or state is created.
Without `--native-opt-in` the command is a usage error (exit 2); when the probe
reports launch unsupported it exits 4 with the probe detail. This gated path
has deterministic injected-host tests only: no live mission launch has
succeeded. Resume remains a library API. Claude needs a valid login or token. Codex requires a writable
`CODEX_HOME`: each Codex launch or resume copies the configured state source
(`ORCH_CODEX_HOME` for the CLI, otherwise an existing `~/.codex`; explicit
missing paths fail configuration) into a fresh mode-0700 disposable directory
under `ORCH_CODEX_STATE_ROOT` or the temp directory, binds it writable as both
`HOME` and `CODEX_HOME` alongside the workspace, and removes it after the run
is reaped (or after a failed start). Only regular files and directories are
copied; symlinks and special files are skipped, individual files above 1 MiB
and content beyond 8 MiB total are skipped, and the source tree is never
modified. By default no writable state is retained. The opt-in live
resume test sets SingleResume on a short-lived adapter. It holds one matching
rollout file of at most 1 MiB in memory for the same mission, assignment,
workspace and session. It consumes that file once in a new disposable home.
The [durable controller](#durable-controller-restart) uses rolling resume
with an encrypted checkpoint across processes. Treat the rollout as confidential. The disposable
path is validated through resolved symlinks and rejected if it would overlap
the workspace or resolve to the filesystem root. Payloads are bounded by the
host policy: by default native content
fields are replaced recursively with `<key>_bytes` and `<key>_sha256`, strings
longer than 4 KiB are digested, and payloads above 64 KiB are reduced to a
`payload_omitted` summary with safe control fields. Raw content requires an
explicit library opt-in (`ContentRaw`) and remains capped. Event delivery
keeps 64 events in memory, spills to an unlinked temporary spool up to 8 MiB
(64 MiB hard bound) and counts dropped observations as
`events_dropped`/`spool_failed` in the terminal event. Digesting is not a
general secret-detection guarantee.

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
The DAG command checks missing prerequisites and cycles. For dispatch and
output checks use [coordinated assignments](#coordinated-local-assignments). While an attempt is active, a generic
transition is refused without writing (`attempt_active`, exit 3).

## Run a local fixture

The worker is an arbitrary local command run synchronously in a disposable Git
copy of an explicit source tree. It is file coordination, **not a sandbox**:
the worker has the current user's filesystem, network and environment access
(its environment is reduced to `PATH`, `HOME`, `TMPDIR`, `LANG` and `TZ`).
Use trusted sources and commands, and no production credentials.

`--isolate` (with the default `--host local`) resolves and probes an isolation
boundary before creating the workspace: `ORCH_ISOLATION` when set, otherwise
`bwrap` from `PATH`, using a minimal credential-free probe environment. The
resolved boundary wraps the worker argv with a read-only host root, fresh
`/proc`, `/dev` and `/tmp`, a writable bind of the workspace and a chdir to it;
the wrapped argv is what the attempt records. A missing or failing boundary
exits 4 and creates no workspace or state. This is filesystem-write
confinement only: the host root remains readable and the network is not
isolated. Real `bwrap` enforcement was validated only in the disposable VM;
on this host `bwrap` still fails (`bwrap: setting up uid map: Permission
denied`) and the command exits 4 without creating state. Without `--isolate`,
local runs remain unchanged and are not a sandbox.

```bash
./var/bin/orch mission run --id M-LOCAL --source tests/fixtures/feature-repo \
  --workspace /tmp/orch-M-LOCAL --timeout 30s -- \
  sh -c './tests/acceptance.sh && ./tests/regression.sh'
./var/bin/orch mission attempts --id M-LOCAL
./var/bin/orch mission attempts --active
./var/bin/orch mission reconcile --id M-LOCAL --attempt 1

./var/bin/orch mission run --id M-FAKE --source tests/fixtures/feature-repo \
  --workspace /tmp/orch-M-FAKE --host fake --scenario success --assignment A-001
```

`mission run` defaults to `--host local` and accepts a mission in `Ready` or
`Verifying`; it requires `--id`, `--source`, `--workspace` and, in local mode,
an argv after `--`. The destination must not exist. `--timeout` is optional;
zero means no timeout. The copy gets its own Git baseline, runs in its own
process group and captures stdout/stderr under `<workspace>/.orch/`. Clean
exit moves the mission to `Verifying` and exits 0. Failure, timeout or signal
moves it to `Failed` and exits 1; SIGINT or SIGTERM cancellation moves it to
`Cancelled` and exits 3. A workspace is kept after every recorded attempt; a
fresh copy is removed only when setup fails before an attempt exists.

`--host fake` runs the deterministic fake host adapter instead of executing a
process. It accepts `--scenario success|failure|crash|timeout` (default
`success`), `--assignment ID` (default `default`) and optional simulated argv
after `--` (default `fake-agent --noop`). `--scenario` and `--assignment` are
usage errors with `--host local`. The same disposable workspace copy is
created, the attempt is persisted with its host name, adapter observations are
appended idempotently with host event identity, and the native session ID is
cached when observed. The controller writes `run.started` and
`run.terminated` and validates but does not duplicate the adapter's control
events. Fake runs update the mission, attempt and journal like local runs, but
no worker process, model call or output verification occurs. Native host
values (`claude`, `claude-code`, `codex`) use the same controller and
observation path only through the explicit opt-in described above;
`--scenario` and `--isolate` are usage errors there.

`mission attempts --id ID` lists one mission's history; `--active` lists open
attempts across missions. `mission reconcile --id ID --attempt N` checks the
recorded `boot_id:starttime` identity from `/proc`. A live worker is refused
with exit 3 and nothing written, even with `--force`. A dead worker is marked
`lost`, the mission moves to `Interrupted`, a `run.reconciled` event is
appended and the command exits 5. Unknown or unrecorded liveness is refused
without writing (`attempt_unverifiable`, exit 5). Only unmanaged attempts
allow an override with `--force` when liveness is unknown. Managed native
attempts require a confirmed dead process even with this flag.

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
`internal/store/sqlite` persists state (schema v7), `internal/host/fake`
provides deterministic host observations, `internal/workspace` validates,
copies and baselines disposable Git workspaces, `internal/execution`
supervises local processes and reads Linux `/proc` identity, and
`internal/host/claude`/`internal/host/codex` adapt the native CLIs with the
shared conformance suite in `internal/host/hosttest` and isolation probing in
`internal/host/isolation`. Other platforms
retain the state CLI and report local process identity as unknown; non-Linux
runtime behavior is untested.

Schema v4 adds host and native session identity to attempts and host event
identity/sequence to events with a unique index for idempotent observations;
the fake-host mission controller lives in `internal/cli/hostrun.go`.

Opt-in live smoke is available through `scripts/live-smoke.sh` and is never
run by `scripts/check.sh` or CI. It refuses unless `ORCH_LIVE_SMOKE=1`,
`ORCH_LIVE_SMOKE_CONFIRM=YES`, an adapter, an authorized budget up to 10 USD
and a bounded timeout are supplied explicitly. Before any paid launch,
`./scripts/live-smoke.sh --check` performs free local preflight only (CLI
probe, boundary verification and, for Codex, disposable state readiness) and
needs no opt-in or budget; it makes no provider call and does not validate
provider authentication or live compatibility. Launch and probe environments
are allowlisted; proxy variables such as `HTTP_PROXY`, `HTTPS_PROXY`,
`NO_PROXY` and their lower-case equivalents must be named in
`ORCH_LIVE_SMOKE_ENV_KEYS` when provider access requires them. If proxy URL
variables are present but any proxy variable is missing from that allowlist,
both `--check` and the paid path refuse before probe or launch. Live logs
retain only allowlisted key names (never values) and numeric usage counters
with plain key names. For the live Codex test only,
`ORCH_LIVE_SMOKE_CODEX_HOME` (fallback `CODEX_HOME`, then an existing
`~/.codex`) chooses the state source and `ORCH_LIVE_SMOKE_CODEX_STATE_ROOT`
overrides the disposable parent directory.
Owner-authorized attempts were executed in a disposable VM with a `0.50 USD`
cap per adapter and failed before a successful turn; see
[`verification/P0.4-vm-live-attempt.md`](verification/P0.4-vm-live-attempt.md).
Follow-up free checks were observed in that VM with temporary fake Codex
state, and the host check fails closed on `bwrap`; no live call was made. See
[`verification/P0.4-isolation-verification.md`](verification/P0.4-isolation-verification.md).
Later [Codex](verification/P0.4-codex-live.md) and [Claude Code](verification/P0.4-claude-live.md)
launch and resume pairs succeeded. Use the [smoke template](verification/P0.4-live-smoke-template.md)
to record a new authorized trial on a host with a working boundary.

The trusted Bash fixture is under `tests/fixtures/feature-repo`; its acceptance
and regression scripts check the fixture feature, not orchestration. See
[`docs/socle.md`](socle.md) for decisions and
[verification records](verification/) for observed results and limitations.

## Upgrade from the original P0.3 CLI (9d644e6)

Stop the old controller after reconciling outstanding runs. Preserve the
database with a SQLite backup and retain its adjacent .runtime directory,
workspaces and logs. Keep the backup private. Work on a separate copy first.
For example, with the SQLite shell and new, unused destination filenames:

```bash
umask 077
sqlite3 .orch/state.db ".backup '.orch/before-upgrade.db'"
sqlite3 .orch/before-upgrade.db "PRAGMA integrity_check"
sqlite3 .orch/before-upgrade.db ".backup '.orch/trial.db'"
./var/bin/orch --db .orch/trial.db mission show --id M-LOCAL
./var/bin/orch --db .orch/trial.db --json mission events --id M-LOCAL
```

Substitute a real mission ID. Opening a database upgrades it in place.
Compare mission revisions, criteria, tasks and event history before switching.
To roll back, stop all writers and point the old executable at a fresh copy of
the pre-upgrade backup. Preserve later writes separately.

Two layouts used schema v2. In the original layout, Intent, Running and
Uncertain runs block migration. Inspect them with the old executable using
`mission run show --id ID --run RUN` and `mission run reconcile --id ID --run RUN`.
If termination cannot be established, keep the backup and investigate before
redispatch. Do not edit user_version. The audited attempts layout continues
through its existing migrations.

Confirmed finished records are archived verbatim in legacy_runs. Their
original run.* event payloads remain in the JSON journal. The new
`mission attempts` lists only attempts recorded under the audited model.
A historical run ID is not an attempt number.

Replace `mission run start` with `mission run --id ID --source SRC --workspace NEW
--timeout 10s -- /absolute/command`. The controller assigns the run ID and
checks the revision. Omit the old --run, --expect and --advisory arguments.
Local execution is trusted by default. Use --isolate when filesystem write
confinement is required. Send SIGINT or SIGTERM to the active controller to
cancel. After a crash, inspect `mission attempts --active` and use
`mission reconcile --id ID --attempt N` for a lost worker.

## Verify and approve a trusted local fixture

The direct transition from Verifying to Succeeded now exits 3. Use a new
mission with a SHA-256 pin for each Bash test. The CLI stores the pins in
the original goal constraints. Existing goals without pins and migrated
legacy run records cannot supply this evidence. Keep their history and
create a new mission for verified work.

Only use this profile with trusted fixture code and a trusted test suite.
Verification executes local code in separate temporary copies with a small
environment. The checks have the local user's filesystem and network access.
Review the scripts and their dependencies first. No native agent attempts
are eligible for this local verifier.

```bash
bin=./var/bin/orch
src=tests/fixtures/feature-repo
work=$(mktemp -d)
export ORCH_DB="$work/state.db"
pins=()
for name in acceptance regression; do
  digest=$(sha256sum "$src/tests/$name.sh")
  pins+=(--criterion "$name:$name passes" --constraint "check:$name:${digest%% *}:tests/$name.sh")
done
"$bin" mission create --id M-CHECK --goal "verify greeting" "${pins[@]}"
"$bin" mission transition --id M-CHECK --to Ready --expect 1
"$bin" mission run --id M-CHECK --host fake --source "$src" --workspace "$work/copy"
"$bin" --json mission verify --id M-CHECK --expect 4
"$bin" --json mission events --id M-CHECK
```

Inspect the criteria, artifact and READY decision. Use the exact receipt ID
from the last check when approving.

```bash
"$bin" mission approve --id M-CHECK --expect 4 --receipt "$receipt_id"
```

Verification keeps the mission in Verifying. Exit 0 means a READY receipt.
Exit 3 indicates a failed or blocked check or missing evidence. An exit of
77 from a Bash check means skipped. Missing and modified scripts are unknown.
Inspect the verification.completed event for details. A newer receipt
supersedes the older one even if the files are restored. Any change to
the artifact or Git revision requires fresh verification. Stale mission
revisions exit 5. Approval records the receipt ID in the transition reason.

The initial profile accepts at most 32 checks, each limited to ten seconds,
with a shared one-minute execution deadline. Inputs are limited to 10,000
entries and 64 MiB of regular file data. Root .git, .orch and .orch-workspace
are metadata. The digest includes relative names, empty directories, regular
file permissions and bytes, including untracked or ignored files. Symlinks,
nested repositories and special files are unsupported. See the
[verification record](verification/P0.5-local.md) for scope and limits.

## Verify native working files

The same pinned criteria, `mission verify` and `mission approve` commands
apply to new Codex and Claude Code attempts. Pin reviewed scripts before
launch, ask the worker to leave edits uncommitted on the initial main
branch, and inspect the receipt before approving. A native launch now
records the controller's original Git revision and artifact digest before
starting the worker. Input files must fit the verification limits above.
Earlier attempts without this baseline cannot be approved.

The controller chooses the verifier from the stored host. For native results
it requires `orch/isolated-bash-v1`. It never falls back to the trusted local
profile. A host without usable system `/usr/bin/bwrap`, Linux namespaces or
the expected merged-/usr layout cannot produce a passing native receipt.
The verifier does not use the worker's launcher override. Each check sees a
read-only /artifact, private /tmp and system executables and libraries. It
cannot rely on Internet access, installed services, project Git metadata or
the operator's home directory.

The receipt's Git revision identifies the controller's launch baseline.
Dirty indicates that the artifact digest differs from that baseline.
Verification and approval require the original loose main ref. A commit,
checkout or packed ref is unsupported in this profile. Keep the controller's
database and temporary directories outside the worker tree, and stop writers
before verification. The result covers the copied files, not Git internals.

Run the local native-verifier tests without invoking a provider:

```bash
ORCH_VERIFY_ISOLATION=1 go test -race -count=1 ./internal/verification ./internal/cli \
  -run 'Test(NativeRealIsolation|NoLocalFallback|NativeVerification)$'
```

See [P0.5 native evidence and limits](verification/P0.5-native.md).

### Mission policy

Use [a versioned JSON policy](../policies/README.md) with `mission create
--policy FILE`. Governed launches require a positive `--timeout`. A blocked
`approval_required` response identifies the exact launch to review and repeat
with `mission run ... --authorize DIGEST`. A `policy_denied` response cannot
be overridden with a digest. Both return the blocked exit code.

### Mixed fixture

Create a [profile](../policies/README.md) with operator grants for launch,
verify and approve on resource `mixed`. Add both of these rules to its array.

```json
[
  {"actor":"controller","action":"delegate","resource":"fixture.uppercase","effect":"allow"},
  {"actor":"controller","action":"invoke","resource":"file.digest","effect":"allow"}
]
```

Use a private source containing input.txt and a pinned check for output.txt.
Leave output.txt absent. The in-process fixture needs no shell command or
native options. Omit require_isolation because the child has no OS sandbox.
Set no_network to select an isolated verifier on supported systems.

```bash
orch mission run --id M --host mixed --assignment child-1 \
  --source "$src" --workspace "$root/ws" --timeout 5s
```

The assignment is an exclusive database-local session key of up to 128 bytes.
Inspect operation.prepared and operation.completed in mission events. Use the
normal verify and approve commands after the attempt exits. See the
[reproducible comparison](verification/P0.6-mixed.md).

### Native assignment followed by a direct digest

Add `--digest-file greet.sh` to a profiled native mission run to request a
direct SHA-256 read after the delegated host exits successfully. The launch
authorization covers the filename. Use a distinct assignment ID. In addition
to normal native controls, grant controller delegate on the canonical host
and controller invoke on file.digest. Both grants are required before dispatch.
The selected file must be a visible, regular workspace leaf no larger than
1 MiB. No model call selects or performs the digest.

The controller journals operation.prepared and operation.completed with
source controller.mixed. Failed or ambiguous operations cannot produce a
successful run. Independent verification and current receipt approval are
still required. See the [native comparison](verification/P0.6-native.md).

### Portable skill discovery

Use explicit catalogue roots. Each root is a local directory containing
one directory per skill, including for external or plugin sources. Scopes
are bundled, user, project, external and plugin. Repeat --root to search
multiple sources. Resolve a name collision by supplying just one root.

```bash
orch --json skill list --root project=./skills --query review
orch --json skill inspect --root project=./skills --name review
orch --json skill doctor --root project=./skills --name review
orch --json skill load --root project=./skills --name review --file references/example.md
```

List reads metadata. Inspect validates the [package](../skills/README.md)
and returns its manifest and full digest. Doctor checks declared platforms
and executable names plus required environment keys, returning exit 4 for missing prerequisites. Load
returns SKILL.md and requested UTF-8 text resources only. Repeat --file as
needed. Supply the last load digest via --if-digest to omit unchanged text.
The selection digest may differ from the full package digest. Discovery,
inspection and loading grant no permission to execute instructions.

### Review a profile change

Choose an existing private profile directory. Use a disposable one for
the first run. A source is a local package directory named after the skill.

```bash
profile=$(mktemp -d)
orch --json skill install --profile "$profile" --name review --source ./skills/review
```

Inspect the manifest and source before repeating the same command with
`--approve DIGEST`, using the preview's approval field. A preview returns
applied=false and writes nothing. Approval identifies the request and exact
bytes for the current operator. The controller never executes the scripts.

| Command | Additional arguments | Effect after approval |
| --- | --- | --- |
| install | --source DIR | Add a previously absent package |
| update | --source DIR | Replace an unchanged, managed package |
| remove | none | Remove the active copy, retaining history |
| restore | --digest SHA256 | Restore an archived version by its full after digest |
| history | none | Read records without changing anything or needing approval |

All commands require --profile and --name. Use `--root user="$profile/skills"`
with discovery commands. Active copies live in skills/ and private records,
snapshots and displaced trees in .orch-skills/ under the selected profile.
Keep both on the same filesystem. Protect the administrative directory and
do not give workers write access. Concurrent controller operations use a
profile lock. Unexpected drift blocks replacement. If activation is
interrupted, inspect the active tree and retained .pending- directory before
retrying. Local archive history consumes disk even after removal.

Use the same preview and approval protocol for profile controls. Pin keeps
the current digest until unpin. Disable removes the active copy from discovery.
Enable restores the archived bytes even if the original source changed.
Enable before updating or removing a disabled package. Lock blocks every
managed change except an approved unlock. These controls belong to the
profile and the original operator UID. An approval digest identifies a
change, not a secret. Use OS isolation to deny worker writes to both profile
directories. A process running with full operator access can edit storage
outside the managed interface.

Use `skill export --profile DIR --name NAME --to PARENT` to preview a
transfer. The existing parent must be outside the source profile. Review
the listed files before repeating with --approve. The export creates a new
NAME directory and never replaces an existing one. Only an unchanged,
unlocked active package can be exported. Use install with the exported
directory as --source to review and import it into another profile.
Compare the preview digest to the exported digest. The recipient records
the local import path as origin. Private profile history and controls stay
with the sender. Review package content for sensitive files before sharing.

### Coordinated local assignments

Use `mission run --host batch --parallel 2 --timeout 30s` with the normal
mission ID, source and new workspace. The controller runs up to eight
independent workers concurrently. Each reads its own pinned Bash script
and verified outputs of direct prerequisites. The controller publishes a
new results/ directory only after all tasks pass. The mission still requires
its independent checks and explicit approval.

The following rules belong in a [version 1 policy](../policies/README.md)
with a private workspace root, a positive attempt budget and a timeout of
at least 30 seconds. Both require_isolation and no_network can be enabled.

```json
[
  {"actor":"operator","action":"launch","resource":"batch","effect":"approve"},
  {"actor":"controller","action":"delegate","resource":"isolated-bash","effect":"allow"},
  {"actor":"operator","action":"verify","resource":"batch","effect":"allow"},
  {"actor":"operator","action":"approve","resource":"batch","effect":"allow"}
]
```

Each task contract is `v1:OUTPUT:SCRIPT_SHA256:OUTPUT_SHA256`. Use plain
lowercase hex for both digests. File names use the task identifier syntax.
The script lives at tasks/ID.sh in the source. For example, given a mission
M in Draft or Ready and a source at $src, create two producers and a consumer.

```bash
mkdir -p "$src/tasks"
printf '%s\n' 'printf A' > "$src/tasks/A.sh"
printf '%s\n' 'printf B' > "$src/tasks/B.sh"
printf '%s\n' 'cat one two' > "$src/tasks/C.sh"
add_assignment() {
  local task="$1" output="$2" expected="$3" script_hash output_hash
  shift 3
  script_hash=$(sha256sum < "$src/tasks/$task.sh" | cut -d' ' -f1)
  output_hash=$(printf '%s' "$expected" | sha256sum | cut -d' ' -f1)
  orch mission task add --id M --task "$task" \
    --contract "v1:$output:$script_hash:$output_hash" "$@"
}
add_assignment A one A
add_assignment B two B
add_assignment C both AB --needs A=one --needs B=two
```

Pin a separate check at creation for the integrated output results/both.
After launch authorization, inspect assignment.started, assignment.verified
and assignment.failed in the run journal. A change to the graph or
parallelism invalidates the earlier launch digest. The current batch host
supports 1–32 tasks, 64 KiB scripts and 1 MiB stdout per task. It requires
Linux and system bubblewrap. Standard error is discarded. Scripts receive a
private temporary filesystem and read-only inputs. Use trusted scripts only.
No CPU or memory quota is provided. A missing prerequisite, execution failure,
output mismatch or publication conflict prevents a successful batch.

### Readiness before approval

Run `orch mission readiness --id M --expect REV --receipt RECEIPT` to
check the latest READY receipt against the current workspace. This operation
uses the same review grant as approve and returns the checked receipt without
advancing the mission. Approval always repeats the validation. A successful
preview grants no authority to publish, deploy or merge.

## Scoped mission memory

Use a trusted local database per project. Schema v5 adds notes on open.
Back up v4 before migration because older binaries reject v5. The following
commands use the same ORCH_DB and an existing mission M.

```bash
orch mission trace --id M
orch knowledge put --scope private --mission M --id routing --expect 0 --file note.txt
orch knowledge search --scope private --query routing
orch knowledge sessions --scope private --query routing
orch knowledge summary --scope private --mission M --query routing
orch knowledge share --scope private --id routing --expect 1 --approve "$digest"
orch mission context --scope shared --id M --query routing --max-bytes 4096
orch knowledge put --scope private --mission M --id routing --expect 1 --file corrected.txt
orch knowledge delete --scope private --id routing --expect 2
```

Review the returned note and set `digest` to its exact digest before sharing.
A note is a UTF-8 summary of up to 8192 bytes supplied by the operator.
Use private (local UID) or project as the origin. Shared is a read view
of explicitly approved records. Scope filters protect CLI selection only.
Anyone with database access can read the underlying data. Keep secrets out.
Correction clears sharing. Deletion leaves a reserved ID and revision.
Backups and SQLite storage may retain deleted bytes.

Search matches all terms across ID, source mission and text. It returns
up to 100 newest matches and flags source mission revision changes.

Use `knowledge sessions` with a nonempty query to find completed runs
that selected matching notes directly. The 100 most recent run and note
pairs include outcome, completion time, note version and digest. The query
searches the same fields as note search. A matching note must remain
visible in the original retrieval scope. Sharing a private note later
does not publish runs that used it privately. Prompts, transcripts,
note text and provider session identifiers are excluded.

For an extractive summary, give `knowledge summary` the consuming mission,
original retrieval scope and search terms. This scans all matching
completed run and note pairs in one SQLite snapshot, including those
beyond the search page. Outcomes count each run once. An exit does not
prove that the artifact passed verification. The result includes up to
eight distinct excerpts from matching notes, newest runs first, with
256 UTF-8 bytes per excerpt. Treat this text as untrusted project data.
The command reads no raw provider transcripts and stores no derived note.
Recompute after corrections. Previously exported results cannot be recalled.

Each read checks the launch sources and any earlier managed turns.
Editing or deleting a source invalidates dependent history and removes
its samples from SQLite format learning. An external source mission
advancing also invalidates the selection. The consuming mission can
advance while its own note version remains unchanged. Charges, audit
events and previously installed skills remain intact.

Context prefers current-mission records within that window, omits stale
and repeated text, and skips optional records that do not fit. The budget
covers the compact JSON result before CLI framing. The entire goal must fit.
Treat retrieved text as untrusted data. No automatic host injection occurs.

Trace projects tasks, dependencies, verified batch outputs and verification
receipts by run ID. Content compares current filesystem bytes and modes
using the existing artifact digest exclusions. Missing or unreadable trees
yield unavailable. A match grants no authority. Use readiness for approval.

## Adaptive context

For a Ready mission with a matching project note, preview before dispatch.

```bash
orch --json mission context --id M --scope project --query routing \
  --format auto --require-note routing --max-bytes 65536
```

Read the entire returned `text`, including policy constraints that can contain
the local UID and workspace root. Review note contents for disclosure to
the selected host. Treat them as untrusted even when shared. Set `digest`
to the reviewed `digest` field. With a configured native host, an authorized
source checkout and an unused workspace path, explicitly opt in to send it.

```bash
orch mission run --id M --native-opt-in --host codex --source "$source" \
  --workspace "$workspace" --timeout 90s --context-scope project \
  --context-query routing --context-format auto --context-require-note routing \
  --context-max-bytes 65536 --context-digest "$digest"
```

Use `claude-code` for Claude Code. Do not combine these options with another
prompt. Launch recompiles the preview and checks the exact message digest.
The transaction opening the attempt checks the selected notes, access and
source revisions again. Its `run.started` context manifest stores metadata
and digests without copying note bodies or the search query.

For a managed native resume, add `--session-summary` to a formatted
preview and `--context-session-summary` to the corresponding
`mission run --resume-from` with its reviewed digest. The compiler
automatically derives a mandatory input from matching notes used in
earlier managed turns in this mission and retrieval scope. An independent
attempt cannot contribute. No matching turn or insufficient budget blocks
the preview. A new session cannot launch with this input.

The compiler omits an optional full note when the excerpt already covers
its exact digest. Use `--require-note` and `--context-require-note` to
retain the whole note as well. The summary includes counts for runs with
matching direct sources, not every subsequent resume. Review all excerpts
as untrusted data. Only the input digest enters the manifest. SQLite checks
the original managed note lineage again at resume admission. This mode
does not summarize private host transcripts or erase earlier host state.

Omitting `--format` keeps the original JSON context behavior above. With
`auto`, `markdown`, `json` or `toon`, the limit applies to the exact UTF-8
message before host framing, excluding CLI metadata. Default 16384 bytes,
maximum 1048576 for preview and 65536 for launch. The compiler keeps the
whole goal, policies, criteria and every repeated `--require-note` selection.
A missing, ambiguous, stale or oversized required input blocks compilation.
The same 100-match search window applies. Optional notes follow in current
mission then newest-first order. Duplicate bodies and stale notes are
skipped. Optional notes fit whole or are omitted.

Auto compares which ranked notes survive, starting with the highest
priority. At equal coverage it prefers Markdown below four retained notes
and TOON otherwise if within 15% of the shortest candidate. Use
`--prefer json` and `--context-prefer json` to override that preference
in auto mode. Explicit formats skip competition. Inspect `choices`,
`reason`, `sources`, `bytes` and `canonical_digest` (compact JSON of the
selected data). The cache holds one rendering per controller in memory,
keyed by renderer version, UID, mission, authorized search results and
options. Every request checks access again. Separate CLI processes do
not share a cache. See the [long trials](verification/adaptive-context.md).

### Token budgets and local context

The following example assumes an existing Ready mission, an operator-selected
directory containing `engineer.md` and `project.md`, an active skill catalogue
and a Go module. Each source group is independently optional.

```bash
orch --json mission context --id M --scope project --query routing --format auto \
  --profiles "$profiles" --skills "$active_skills" \
  --graph-root "$module" --package internal/cli \
  --model gpt-5.6-luna --window 128000 --used 34000 --reserve 8192 \
  --max-bytes 65536
```

Use a clean relative package path such as `internal/cli` or `.` for the
module root. For native launch repeat the options with a `context-` prefix
(e.g. `--context-profiles`, `--context-skills`, `--context-graph-root`,
`--context-package`, `--context-model`, `--context-window`, `--context-used`
and `--context-reserve`) alongside the reviewed digest and native flags above.

The example allocates 85808 estimated tokens and independently limits bytes.
The window is your allocation. Subtract previous usage and reserved capacity
for output, tools and host overhead. Token mode compares candidate token
counts after coverage. Model labels `gpt-5.6-luna` and
`claude-haiku-4-5-20251001` default to local `o200k_base`. For other labels
choose `--tokenizer o200k_base` or `--tokenizer cl100k_base` explicitly.
These reference counts do not set the host model or predict billing.
Claude's internal tokenizer may differ. Omitting all token flags keeps
byte-only ranking.

- Profiles are two nonempty UTF-8 files up to 8192 bytes each. Keep the
  directory under operator control. No home directory discovery occurs.
- Skills are ranked by distinct matching words from the goal and query.
  Names carry weight three, metadata one. The first three positive matches
  in score then name order supply inspected SKILL.md files up to 16 KiB each.
  This neither runs scripts nor grants tools. Select an active catalogue
  with only skills authorized for the host.
- The static graph follows local Go imports from the selected package
  and records declarations, imports, filenames and file digests. The
  first file also carries the root `go.mod` digest. Any manifest edit
  requires a new preview, even when the package names stay unchanged.
  The graph omits raw dependency directives and does not track `go.sum`
  or dependencies outside the module. Bounds
  are 256 files, 1 MiB per file and 8 MiB total. Tests are excluded.
  Build tags and replacements are unsupported. A selected package or
  followed import below another `go.mod` blocks compilation. To inspect
  a nested module, select it explicitly as the graph root.
  Use a trusted immutable checkout corresponding to the intended source.

These local inputs are pinned as untrusted data in every rendering.
Missing requested profiles, unreadable graph inputs or insufficient room
block compilation. Review all data sent to the host. Local files are read
again during compilation, outside the SQLite transaction. Input digests
and token metadata appear in the launch manifest.

### Incremental sessions

Embedded controllers can call `contextpack.Continue` with a fresh authorized
snapshot. Start with a nil checkpoint and empty session, confirm a successful
verified turn using `Turn.Confirm`, then supply that checkpoint and observed
session ID on the next turn. Dispatch continuations through the same host's
`Resume`. Keep a dedicated sequential Codex adapter with `RollingResume`
enabled and call `ForgetRollout` at teardown. Repeat critical note IDs in
`Options.Require`. Changed records and mandatory inputs are sent again.
If a previous record becomes stale, disappears or loses access, start
a new session. Existing host history cannot be erased by a prompt.
For long catalogs with a known working set, put the active note IDs in
`Options.Require` on turn one to rank them first. On later turns keep
those IDs for focused replay or clear them to send only changes. The
goal and local inputs remain mandatory in either mode.
Checkpoints stay in memory by default. Standalone CLI launches always send a
self-contained reviewed prompt. See [live resumes](verification/session-context.md).

### Managed native turns

Run only with explicit provider consent, a pinned model in the native
profile and a configured isolation boundary. The CLI label records the
operator's model selection and does not change provider settings. Keep
the workspace, native client, profile, controller key and database stable.
The default boundary hides host /tmp. Provision separate private directories
under /tmp for the checkpoint and key, outside source and workspace.
They must survive the intended interruption. This setup covers process
restarts. Temporary storage may be removed on reboot. Keep the database
outside worker mounts. Never run with an untrusted launcher.

The following example uses an existing Ready mission M. Both run commands
can incur charges. Review the first result and supply its actual run ID
before continuing. The examples assume a pinned Codex profile, a new
absolute workspace path and a private parent directory in /tmp.

```bash
private=$(mktemp -d /tmp/orch-turns.XXXXXXXX)
mkdir -m700 "$private/state"
export ORCH_RESTART_KEY="$private/key"
(umask 077 && head -c 32 /dev/urandom > "$ORCH_RESTART_KEY")
common=(--id M --host codex --native-opt-in --assignment edit --timeout 120s
        --workspace "$workspace" --checkpoint-dir "$private/state"
        --native-model gpt-5.6-luna --budget-nusd 1000000000 --reserve-nusd 250000000)
orch --json mission run "${common[@]}" --source "$source" --prompt-file "$first"
orch --json mission budget --id M
```

After checking the recorded attempt and workspace, continue with a new
reviewed prompt while the mission is Verifying.

```bash
orch --json mission run "${common[@]}" --resume-from "$run_id" --prompt-file "$next"
```

The second command reuses the workspace. Every attempt rechecks launch
policy, workspace digest, session identity, previous note permissions and
remaining budget. The first compiled turn fixes the retrieval scope for
the native session. A raw prompt preserves it. Start a separate mission
to use another scope. If an older history mixed scopes, the first
mixed turn and its descendants cannot supply summaries, feedback or
economic samples. Further resumes are blocked. Earlier coherent turns
remain eligible and charges stay in the ledger.

A deleted source blocks future continuation and cannot
erase copies already delivered to a provider. A successful terminal event
permits another turn. Independent verification and approval are still
required for delivery. Interrupted or uncertain dispatches require
reconciliation. A checkpoint alone cannot close an active SQLite attempt.
Managed Claude Code and Codex launches and resumes require Linux
process identities and `/bin/sh`. The controller records its own identity
with the reservation. An anonymous pipe holds the isolation launcher
until the controller commits the worker identity to SQLite. The launcher
inherits the registered PID on exec. A closed pipe prevents dispatch.

| Observation | Reconciliation and budget |
|---|---|
| Gated launch refused before registration | The attempt fails with zero charge. |
| Controller confirmed dead before registration | Reconcile once. The event records `dispatch=not_started` and releases the reservation. |
| Registered worker confirmed dead | Mark lost. Keep the reservation if billing is unknown. |
| Relevant process alive or unverifiable | Leave the attempt open, including with `--force`. |
| Older managed attempt without either identity | Keep blocked pending independent investigation. |

The registered worker may still have been waiting for release. Its death
alone cannot prove whether a provider received the request. Reconciliation
does not retry a launch, clear a pending protected checkpoint or grant
permission to continue. A terminal provider receipt still needs independent
validation.

#### Recovering a staged terminal result

After an interrupted managed turn, check for a staged result **before**
declaring the attempt lost. Use the original database, private checkpoint
directory, workspace and restart key. For example, for attempt 1 run

```bash
orch --json mission reconcile --id M --attempt 1 --checkpoint-dir "$private/state"
orch --json mission attempts --id M
orch --json mission budget --id M
```

This recovery path rejects `--force`. It requires the most recent turn,
its authenticated staged success, the original operation and session,
one matching adapter result and the unchanged workspace digest. An open
attempt also requires confirmed process death. A pending reservation
without a staged success cannot satisfy these conditions.

If SQLite still has an open attempt, the command records its terminal
event and cost once. If the SQLite transaction already committed, the
command checks the existing artifact and charge and finalizes only the
checkpoint. The result field `finished_attempt` distinguishes the first
case from the second. The mission remains in Verifying for independent
checks. The command never launches or resumes an agent. A second recovery
of the same finalized checkpoint is refused. An ordinary lost-attempt
reconciliation is a separate decision and prevents later settlement
as a successful turn.

The budget unit is one billionth of a US dollar. Managed launches and
resumes pass the requested model to the native CLI. Claude Code also
receives the turn reservation as `--max-budget-usd`. Codex uses local
admission control only. Neither path guarantees final provider billing.
Unknown costs retain the reserved amount. Claude supplies reported charges. For gpt-5.6-luna the
Codex estimate uses the trial rates of USD 0.20 per million uncached input
tokens, 0.02 cached and 1.20 output. Check for cumulative counters.

Use `--history sqlite:start` for initial context previews or `--history
sqlite:resume` for resumed prompts. Set `--workload` to the assignment,
`--model` to the pinned model and `--cost-basis` to reported for Claude or
estimated for Codex. Use the context-prefixed flags on dispatch. Only
charged compiled attempts with matching metadata enter the projection.
SQLite also requires the original launch scope to match the preview
scope, even for launches without notes. Records missing the scope still
count toward the budget but cannot influence a format decision.
With `--session-summary`, use `sqlite:resume`. Only prior resumes that
included the summary input contribute to this projection. A review file
must label these examples with mode `summary`. The file format has no
scope field, so keep each reviewed file within one retrieval scope.
The latest independent verification must be READY for the exact output
digest to count as a success. Other charged samples count toward cost.
Raw prompts carry no format evidence.

### Redirecting a native mission

A local operator can set the next instruction while a managed native
turn is running or after a successful turn in Verifying. The active agent
finishes its current turn. The redirect cannot interrupt tool calls or
change the mission goal, model, assignment, permissions or spending limit.
Use the same protected project database as the running controller.
Back up v15 before opening it with v16. All controllers sharing this
database must be upgraded together.

The example reuses the variables from [managed native turns](#managed-native-turns).
Keep the reviewed instruction file outside the worker workspace, preferably
under the private controller directory hidden by the isolation boundary.

```bash
orch --json mission attempts --id M
request=$(orch --json mission redirect --id M --run "$run_id" --prompt-file "$next")
redirect_id=$(jq -er '.result.id' <<<"$request")
orch mission redirect --id M --history
```

The redirect record stores a digest, timestamps, run binding and state.
It excludes the instruction text and file path. Scheduling a redirect
does not start a provider or reserve money. A pending redirect prevents
unrelated launches, verification and approval. To release this constraint
without launching, use `orch mission redirect --id M --withdraw "$redirect_id"`.
Queue a new request to change the instruction. IDs are single-use.

After the current turn succeeds, review the workspace and remaining
budget. Only run the following command with provider authorization.
It can incur charges.

```bash
orch --json mission run "${common[@]}" --resume-from "$run_id" \
  --redirect "$redirect_id" --prompt-file "$next"
```

A different file path with identical bytes is accepted. Changing a newline
changes the digest. Approval-bound launches include the redirect ID.
A failed budget or policy check leaves the request pending. Admission is
atomic with the next turn's reservation. The state `admitted` identifies
that attempt, even if the provider never starts. Consult attempts and
reconcile any unknown effect before taking further action. Withdrawing
a request cannot undo admission or stop an active worker.

For a compiled instruction, preview after the previous turn succeeds
so the mission revision is current. The preview is an alternative to
the file-based request above.

```bash
preview=$(orch --json mission context --id M --scope project --query routing --format toon)
digest=$(jq -er '.result.digest' <<<"$preview")
request=$(orch --json mission redirect --id M --run "$run_id" --context-digest "$digest")
redirect_id=$(jq -er '.result.id' <<<"$request")
# This resume can incur charges.
orch --json mission run "${common[@]}" --resume-from "$run_id" --redirect "$redirect_id" \
  --context-digest "$digest" --context-scope project --context-query routing --context-format toon
```

The same procedure supports Markdown and JSON. History prefixes these
digests with `context:`. Recompilation must reproduce the preview with
current sources. Passing the rendered text as a raw file is rejected.
The operator must withdraw stale instructions before replacing them.
Older Codex checkpoints whose transcript was overwritten during finalization
cannot be restored from that copy. Keep the affected attempt for reconciliation.

#### Authorizing a remote redirect

The controller owner can authorize a peer to queue one specific reviewed
instruction over mutual TLS. The owner keeps control of withdrawal,
verification and provider launch. The operator must be able to review
the same prompt or context digest independently. Keep the prompt and
checkpoint on the controller. Do not send credentials, keys or prompt
files through this channel.

On the controller, use the mission database and current native run.
Generate the authorization fragment in a private directory. Review the
mission, run, operation, digest and previous redirect ID (`after`).
Zero means no previous decision. Generating this fragment creates
no redirect. A pending request must be resolved before planning another.

```bash
umask 077
orch --db mission.db --json mission redirect --id M --run "$run_id" \
  --prompt-file "$next" --plan | jq -e '.result' > decision.json
```

Prepare two independent [TLS grant files](#result-delivery) with a
dedicated channel, short expiry and opposite peer pins. Install the
same reviewed fragment on both sides using a trusted administrative
channel. Each side merges only the fragment into its own local grant.
Use fresh output paths. Keep all files outside worker access.

```bash
# On each side, using that side's private TLS configuration
jq -s '.[0] * .[1]' tls.json decision.json > redirect.json
# On the controller, using an explicit local bind address
orch --db mission.db workflow receive --channel redirect.json --listen "$bind"
# On the operator machine
orch --json mission redirect --id M --run "$run_id" \
  --prompt-file "$reviewed_copy" --remote redirect.json
```

For compiled context, use `--context-digest "$digest"` instead of
`--prompt-file` in both commands. The channel uses mode `redirect`,
one mission ID in `sessions` and a contract over the exact plan.
Workflow observation, supervision, worker and delivery grants cannot
authorize this request. The receiver reloads the grant on every
`POST /v1/native/redirect`. The wire request carries version, action,
channel, mission ID and contract digest. No remote fallback opens a
local mission database.

After `delivery_unconfirmed`, repeat the identical request with the
same valid grant or inspect the controller's local history. A matching
local decision in the same slot is equivalent. The receipt reports
its current state, including `withdrawn` or `admitted`. It cannot prove
which peer queued it first. A different intervening instruction closes
that slot. Revoking the grant stops further requests. Use local
`--withdraw` to remove pending intent. As with local redirects, a
separate authorized resume must supply the actual bytes or recompile
the reviewed context.

### Native billing reconciliation

Back up the project database before opening it with schema v16.
Schema v14 added final charges keyed by native operation, v15 added
[workflow events](#workflow-events) and v16 records [redirects](#redirecting-a-native-mission).
Older executables
reject the upgraded database. Inspect one mission with

```bash
orch --json mission budget --id M --details
```

Each terminal entry includes a binding digest over its immutable run,
assignment, model, generation, outcome, artifact and initial budget
observations. Select the matching run and its binding, verify the final
amount against a single local billing record, then submit both together.

```bash
orch --json mission settle --id M --run M-run-1 --binding "$binding" \
  --charged-nusd 35000000 --receipt /private/billing/M-run-1.line
```

The operator attests to the attribution and amount. The controller reads
a nonempty regular file up to 1 MiB, stores its SHA-256 digest and keeps
the file contents out of SQLite. It does not consult the provider. Supply
zero explicitly for confirmed free usage. Repeating the exact submission
returns the current ledger. Another source or amount for the same turn
is refused. One record digest may fund only one native run or workflow
in the same database. A modified or re-encoded file has a different digest.

The final charge replaces that turn's hold, report or estimate in the
admission calculation. The original observation remains available under
`observed_nusd`. Subtract `held_nusd`, `estimated_nusd`, `reported_nusd`
and `billed_nusd` from the limit to obtain `remaining_nusd`. An overrun
produces a negative balance and blocks new reservations. Settlement cannot
approve work, change an outcome, reopen a session or release a checkpoint.

For invoice-only format selection choose `--cost-basis billed-codex` or
`--cost-basis billed-claude-code` with the corresponding SQLite history.
These projections include confirmed zero charges and omit unbilled runs.
The original estimated and reported projections remain available for
comparison. File histories accept only reported or estimated observations.

### Durable controller restart

Use `internal/continuity` from a dedicated controller to opt in to persistent
turns. A fresh controller must independently authorize the same mission,
host and assignment. Keep the local profiles and checkout stable. The
embedded API is separate from standalone `mission run`.

1. Create an operator-owned directory with mode 0700 outside the worker
   workspace and sandbox mounts. Call `continuity.Begin` with the provider,
   mission, assignment, model, canonical workspace path, expected number
   of committed turns and current artifact digest. Defer `Lease.Close`.
   The durable pending record must precede dispatch.
2. For the first turn start a new host. Otherwise restore the previous
   confirmed context with `contextpack.Restore`, reload fresh authorized
   sources and compile with `Continue`. Restore the previous Codex rollout
   into a fresh rolling adapter with `LoadRollout`. Claude Code needs its
   original private host profile and workspace. Use `Resume` with the
   recorded session identity. Never silently replace an unavailable session.
3. Verify completion, identity, usage, scope and artifact before calling
   `Confirm` and `Checkpoint.Encode`. For Codex move the bounded transcript
   using `TakeRollout`. Commit a snapshot containing those bytes, the
   native session ID, new artifact digest and used tokens. Close the
   controller before a later process attempts the next generation.

Before the first reservation set `ORCH_RESTART_KEY` in the controller
to the canonical absolute path of a private, single-link file holding 32
random bytes. Provision the file once in a separate trusted key directory
outside both the workspace and checkpoint directory. Keep the key available
across restarts. Exclude it and the state from worker mounts and backups
accessible to workers. Never put key bytes in arguments or environment
variables. A disposable example in an existing private directory follows.

```bash
export ORCH_RESTART_KEY="$(mktemp "$key_directory/restart.XXXXXXXX")"
head -c 32 /dev/urandom > "$ORCH_RESTART_KEY"
```

AES-256-GCM authenticates the checkpoint and canonical directory using
a fresh random nonce for every write. Atomic rename and fsync protect
publication. The encrypted record includes context fingerprints, native
identity and potentially a sensitive Codex transcript. The provider's own
profile, workspace and cost ledger remain separate. Old plaintext v1
files and wrong or missing keys fail closed. Finish existing v1 sessions
with their original controller or begin a newly authorized mission in a
fresh directory after reconciling outstanding effects. Retain the expected
generation independently to detect rollback. Erase disposable profiles,
keys and state when retention ends.

`Commit` combines `Stage` and `Finish`. After a verified stage, the next
`Begin` checks the next generation and current digest under the directory
lock and reports `Recovered` once. For an interruption before stage,
correlate `Lease.Operation()` with a separate trusted supervisor before
dispatch. On receipt of independent terminal and acceptance evidence,
call `continuity.Reconcile` with the original generation, operation ID,
before digest and verified snapshot. The controller recalculates the
workspace digest and applies a matching receipt once. The caller must
authenticate the supervisor and verify external effects. A worker's
assertion alone cannot establish termination. Without a receipt the
reservation remains blocked. A missing native profile still requires
operator intervention.

For ongoing selection, use `contextpack.Record` with a stable attempt ID,
including charged failures, in a dedicated controller directory. Reload
the ledger through `ReadHistory` for each decision. A duplicate observation
is idempotent. Conflicting reuse of an ID fails. The native release
experiment enables writes with `ORCH_EVAL_LEDGER` and selects
`ORCH_EVAL_FORMAT` from `markdown`, `json`, `toon` or `auto`. Auto requires
an existing ledger. `ORCH_EVAL_STOP_AFTER_STAGE=2` leaves the second
verified turn staged for a fresh controller. These switches apply to
`--live-restart` only.

### Mission knowledge graph

```bash
orch --json mission graph --project P --id M --from Task:A --depth 2
orch --json mission graph --project P --id M --scope project --query routing --format turtle
orch --json mission context --id M --scope project --query routing --format auto --knowledge-project P
```

The graph is derived from the mission journal, task dependencies,
launch manifests and verification receipts. Skill versions are represented
by instruction digests. Content status is recomputed against the current
workspace. Edges are traversed in either direction up to eight hops.
The project label namespaces the export. It grants no permissions.
With both scope and query, mission references include current matching
notes from this mission. Run `uses` edges identify the exact versions
selected at launch, including authorized notes from another mission.
These edges follow the session search rules and limit within this mission. Bodies, prompts and native session IDs are
excluded. The compiler includes the graph as an untrusted input and handles
notes separately through normal source and budget checks. Use
`--context-knowledge-project` at launch. See the [vocabulary and validation
shapes](../ontology/README.md).

### Cost-aware selection

From the repository root, derive an operator-reviewed history from archived
measurements without starting a provider.

```bash
go run ./evals/native --learn catalog < evals/results/long.jsonl > catalog.jsonl
go run ./evals/native --learn catalog-session < evals/results/sessions.jsonl > session.jsonl
orch --json mission context --id M --scope project --query routing --format auto \
  --model gpt-5.6-luna --window 64000 --history catalog.jsonl \
  --workload catalog --cost-basis estimated
```

Use `--context-history`, `--context-workload` and `--context-cost-basis` for
reviewed dispatch. Each JSONL record contains a unique id, model, workload,
basis (reported or estimated), format, mode (full, resend, focused, delta or summary),
positive usd and a verified boolean. Keep failures in the data. Trust only
independently audited histories from comparable missions. The reader bounds
files at 4 MiB and 10000 observations. It rejects duplicates. It does not
authenticate external data.

For a given model, workload and basis, each format and mode needs at least
two verified successes and an observed success rate of at least 80%.
Among eligible renderings with the best ranked source coverage, choose
the lowest total observed USD divided by verified successes. The numerator
includes failures. Explicit formats and preferences take precedence.
Insufficient observations fall back to the existing size and coverage
rules. The selected estimate is visible in `economy`. Standalone prompts
use `full` for initial prompts. Use `resend` for complete prompts in an
existing native session. A reviewed JSONL file needs `--history-resume`
on `mission context` to preview a complete resend. Omit this preview flag
for SQLite, which uses `sqlite:start` or `sqlite:resume` directly.
Dispatch derives the phase from `--resume-from`. A summary uses
`summary` instead. Skill usage requests append `+reports` to the mode.

For older files that mixed starts and resends as `full`, regenerate the
observations from audited turns before reuse. Keep the original ledger
for verification. A mixed file alone cannot establish the phase.

On a confirmed resume, an embedded controller can supply `Options.History`
and `History.Focus` to compare resend, focused and delta at identical
source coverage. Never omit IDs in `Options.Require`. See the
[eight-hour replay](verification/endurance.md#replaying-the-corrected-selector).
These are local empirical rankings. Correlated turns, cumulative native
counters and model changes can bias them. The algorithm grants no budget
authority, never changes the configured provider and makes no paid probes.

## Mission skill feedback

At creation, pair a pinned acceptance check for criterion `C` with the
additional constraint `--constraint skill:skill-greet:C`. Use the exact
input ID from context compilation. Each skill may have one binding.
Run with the reviewed compiled context, then verify the artifact.

```bash
orch --json mission feedback --id M --draft
orch --json mission improve --id M --receipt "$failed_receipt" --profile "$profile" --name greet --source new/greet --suite cases.json
```

A compiled preview includes `skill_discovery` for declared or selected
skills. The launch records its own discovery results alongside the input
digests. Reasons describe discovery at that time. A later catalogue
change does not rewrite history. Identical rendered bytes can have
different discovery reasons. Old records may have no reason.

| `discovery` | Meaning |
| --- | --- |
| `not_requested` | No catalogue was supplied to the compiler. |
| `missing` | The requested ID was absent from that catalogue. |
| `no_match` | The entry had no matching search terms. |
| `rank_limit` | It matched but ranked below the three selected entries. |
| `selected` | The instruction digest appears in the compiled input. |

To ask the agent how it used each selected skill, opt in during both
preview and launch. Review the rendered prompt including the extra
reporting instructions. The same options work with JSON and TOON.

```bash
orch --json mission context --id M --format markdown --scope project \
  --query greet --skills "$root" --skill-reports
# Include --context-skills "$root" --context-skill-reports on the reviewed launch.
orch --json mission feedback --id M | jq '.result.skills[] |
  {skill, discovery, reported_use, report_event, status, receipt_id}'
orch --json mission graph --id M --project P \
  --from SkillObservation:M-run-1/skill-greet --depth 1
```

The optional `usage-report` input requests a standalone assistant
message containing the exact `orch-skills/v1` line with each question
mark replaced by `used`, `skipped` or `unknown`. Each entry includes
the skill ID and SHA-256 of its instructions. The controller compares
the message length and digest from the normal host policy against
the possible lines for up to three selected skills. No raw mode is
needed. Additional prose, whitespace or splitting a line across
messages can prevent a match. Missing `reported_use` means no eligible
report. Contradictions yield `conflicting` without a single event ID.
Self-reports cannot approve a change or override a failed check.

If no skill matches, no reporting input is added. SQLite separates
launches with the extra input before applying the history limit.
In reviewed history files append `+reports` to the mode only for inputs
containing the request, for example `full+reports` or `summary+reports`.
Whether the agent replied does not change this cost classification.

Feedback joins each run's instruction digests with its latest verification.
`not_selected` means a declared input was absent. `loaded` records inclusion
in the prompt. `passed` means the bound check passed while another gate
remains open. `verified` requires that check and a READY receipt with a
matching workspace. These observations cannot establish whether a model
relied on specific instructions.

A `source_revoked` finding retains the instruction digest for audit.
The graph omits the affected skill observations and the report hides
self-reports. The finding cannot authorize a proposal, even with a preview obtained before
revocation. The controller checks visibility again on each approval.

For a current failed check, optional `--draft` returns a proposed
`SKILL.md` append with the base instruction digest and receipt ID.
The draft quotes the approved criterion and can expose project text.
Review its relevance and confidentiality before copying it to a candidate
with the matching base. No files change. The draft alone supplies no
evidence of improved behavior. A stale workspace, revoked source or
superseding pass withdraws the suggestion on the next read.

A failed check suggests review. Supply a candidate that changes SKILL.md
and passes the [matched suite](#matched-skill-evaluation). Inspect the
preview, then repeat the same command with `--approve "$approval"`.
The controller rechecks the latest receipt and workspace at request time.
The active instructions must match the failed run. Keep the workspace
stable while approving. The profile records the receipt ID, instruction
digest and suite digest. To roll back, preview `skill restore` with the
profile, name and `--digest` set to the promotion's `before` value,
then confirm with the restore preview's own approval.

## Matched skill evaluation

```bash
orch --json skill evaluate --previous old/greet --candidate new/greet --suite cases.json
orch --json skill promote --profile "$profile" --name greet --source new/greet --suite cases.json --evidence M-1
```

Use this suite for a candidate whose references/greeting.txt contains
exactly `hello {{input}}` without a trailing newline.

```json
{"schema_version":"1","cases":[{"resource":"references/greeting.txt","input":"Ada","expected":"hello Ada"}]}
```

The offline reference-template/v1 engine keeps the input unchanged as
baseline. For each package it reads the named reference as UTF-8 and
substitutes exactly one literal slot. Missing references, invalid templates
and output mismatches remain in the report. Up to 128 matched cases in
one MiB. Reports use case numbers, digests and fixed labels. Keep the suite
and both packages privately to reproduce the result. Digests permit
correlation. The command can succeed with failed trials.

Promotion compares against the installed package. Review the full diff
and repeat with `--approve TOKEN` only if appropriate. All candidate cases
must pass with a gain over the previous package. History binds the supplied
evidence ID and suite digest to the change. The operator checks that the
ID points to a relevant problem. Use skill restore with the previous digest
to reverse a promotion. Ordinary skill update remains available without
evaluation. No model, script or package instructions run in this comparison.

## Consolidating overlapping skills

For two installed skills, inspect both instruction bodies, metadata and
resources before approval. The primary keeps its header, including its
description. The contributor body is appended under its name. Identical
resources are shared. Only non-executable files under `references/` can
be added. Conflicting paths, differing tools, environment requirements
or platforms, locks and pins block consolidation.

For example, both packages may supply `references/common` containing
`hi {{input}}`. Only farewell supplies `references/exit` containing
`bye {{input}}`. Save the following as `overlap.json`.

```json
{"schema_version":"1","cases":[{"resource":"references/common","input":"A","expected":"hi A"},{"resource":"references/exit","input":"B","expected":"bye B"}]}
```

```bash
orch --json skill consolidate --profile "$profile" --name greet --from farewell --suite overlap.json
orch --json skill archive --profile "$profile" --name farewell --into greet
```

Run each command separately. Inspect its preview and repeat that command
with its own `--approve TOKEN` before advancing. Save the first preview's
`before` digest as `OLD`. At least one case must pass on both originals
and one must pass on the contributor while failing on the primary.
Every case must pass on the merged package. This checks template outputs.
Review instruction compatibility separately.

The first approval publishes greet and leaves farewell available.
The second archives farewell only while the paired revisions still match.
History retains approval, peer revision, content and suite digests.
If interrupted between steps, inspect both histories before continuing.
To undo, enable farewell if archived, then restore greet. Preview and
approve each operation separately.

```bash
orch --json skill enable --profile "$profile" --name farewell
orch --json skill restore --profile "$profile" --name greet --digest "$OLD"
```

## Local workflow checks

Run `orch --json workflow run --profile policy.json --spec workflow.json`.
Use an existing trusted, writable workspace root and grant each tool
individually through the controller policy. Example policy.json follows.

```json
{"version":1,"workspace_root":"/tmp","timeout_seconds":30,"max_attempts":1,
 "require_isolation":true,"no_network":true,
 "rules":[{"actor":"controller","action":"invoke","resource":"browser-dom","effect":"allow"},
          {"actor":"controller","action":"invoke","resource":"contains","effect":"allow"}]}
```

Example workflow.json exercises the rendered state.

```json
{"version":1,"id":"QA","input":"<button disabled>Save</button><script>document.querySelector('button').disabled=false</script>",
 "steps":[{"tool":"browser-dom"},{"tool":"contains","match":"<button>Save</button>"}]}
```

All grants are checked before the first step. Each step receives the
previous value. contains and excludes assert literal text. replace changes
the first match to the supplied with string and fails on absent text.
browser-dom loads a disposable local page in /opt/google/chrome/chrome
inside Bubblewrap with no host network or existing profile. Use trusted
fixtures. The sandbox exposes /usr and Chrome read-only. It provides no CPU
or memory quotas. No arbitrary URL, model routing or fallback is provided.

The timeout applies to the whole invocation. Limits are 32 steps and one
MiB for the spec and each result. Reports contain decision and content
hashes. Failure retains the completed prefix and attempted step without
an output hash. Each CLI invocation is independent. Set ORCH_VERIFY_BROWSER=1
to enable the Chrome regression test in addition to ordinary checks.

## Optional process provider

The [reference adapter](../providers/reference.sh) is a deterministic
offline provider for the two v1 process operations. Review the entire
script before authorizing its SHA-256. Use a policy like the workflow
example with controller rules granting delegate on
`delegate.uppercase@sha256:HEX` and invoke on `direct.sha256@sha256:HEX`.
Replace HEX with the lowercase digest of the exact script. Each requires
its own allow. Omitting the provider disables these operations.

```json
{"version":1,"id":"mixed","input":"abc","steps":[{"tool":"delegate.uppercase"},{"tool":"direct.sha256"}]}
```

```bash
orch --json workflow run --session mixed-1 --profile policy.json --spec mixed.json --provider providers/reference.sh
orch --json workflow status --session mixed-1
```

The header must be `# orch-provider-v1` followed by LF. The adapter
receives a fixed operation name and a generated operation ID as positional
arguments and reads the file input in a disposable read-only directory.
It writes ASCII-uppercase bytes or the prefixed lowercase SHA-256 to
stdout without an added newline. The controller checks exact bytes,
exit, deadline and permission. By default each call has its own Bubblewrap process
and no host network. Results include distinct operation and decision IDs.
The external script is limited to 64 KiB and inputs to one MiB.

Schema v6 adds single-use workflow sessions. Back up older databases
before opening. Supplying --provider requires --session. Session IDs are
unique per database. A reservation binds the workflow, profile and adapter.
A crash may leave reserved status. Inspect uncertain effects manually.
Neither reserved nor unverified indicates termination. Verified covers
the declared checks only. Operator-provided scripts must be trusted.

### Docker provider execution

Use `--provider-backend docker` with a trusted `--provider` for the two
v1 operations above. The controller, inline transformations and browser
keep their existing execution paths. This option is specific to workflows.
It grants no shell interface to remote peers. Never grant a worker access
to the host Docker socket. The trusted controller needs local Docker
administration access. Review the image and provider script before use.

```bash
opts=(--provider providers/reference.sh --provider-backend docker)
orch --json workflow capabilities --profile policy.json "${opts[@]}" |
  jq '.result | {provider_backend,provider_digest,provider_image,tools}'
```

Capabilities checks local policy and executable presence without starting
a container. Verify the returned image ID is installed on the local engine
at `unix:///var/run/docker.sock`. The controller pins one tested Linux
Debian bookworm-slim image by full ID and never pulls it. The provider
digest hashes the bytes of `docker-v1`, NUL, that full ID with its
`sha256:` prefix, NUL and the exact script. Use the returned digest in
both provider rules after independent review. Local script grants do
not authorize a Docker call. Keep these options on schedule, tick, wait,
work, retransmission and review.

```bash
orch --json workflow run --session mixed-docker-1 --profile policy.json \
  --spec mixed.json "${opts[@]}"
```

Every call uses a fresh unprivileged container with no host mounts,
external network, capabilities or Docker log driver storage. A fixed
stdin archive supplies the script and input in a writable 4 MiB tmpfs.
The root filesystem is read-only. The startup checks require cgroup v2,
128 MiB of memory, a CPU quota and a 32-process ceiling. Output is
compared while streaming. The controller checks termination and removes
its container. A separate internal deadline starts at container launch,
rounded up to seconds. It bounds execution after controller loss.

After a crash, inspect the exact local engine and identify the operation
from the reviewed trace or container label. If ownership is uncertain,
leave the container alone. A created or exited container can be removed
using its full ID and matching operation. A running one is refused.

```bash
docker --host=unix:///var/run/docker.sock ps -a --no-trunc \
  --filter label=org.7codagents.orch.provider-v1 \
  --format '{{.ID}} {{.Status}} {{.Label "org.7codagents.orch.provider-v1"}}'
orch --json workflow docker-cleanup --container "$FULL_ID" --operation "$OPERATION"
```

Cleanup validates the image, label and state. It neither replays work
nor settles a reservation. A lost create response may leave an object
without a known ID. Reconcile the engine and review the dispatch before
any further action. No automatic reassignment is provided.

## One-time scheduling and supervision

```bash
orch --json workflow schedule --session qa-1 --at 2026-12-29T12:00:00Z --profile policy.json --spec workflow.json
orch --json workflow wait --session qa-1 --profile policy.json --spec workflow.json
orch --json workflow status --session qa-1
orch --json workflow history --limit 20
orch --json workflow cancel --session qa-1
```

Use the same database throughout. Schema v7 adds the due time in Unix
seconds. Schedule checks the profile and records a one-time contract.
It starts no daemon. Start wait separately, including after a restart.
Supply the original files and the same --provider when applicable.
Wait snapshots them on startup. Changes to the files after that point
do not revoke the snapshot. Use cancel to revoke a pending session.

The database stores a digest of the parsed inputs, including the policy
and timeout. Raw bodies are not stored. Only one caller can claim a due
session. A late waiter may run immediately. An early workflow run with
the same ID is refused. History lists the last state per session, up to
100 entries. Schema v9 stores the bounded step report with the terminal
state in the same transaction. Use `workflow result --session qa-1` after
restarting. A cancelled claim or an older session without a report cannot
supply a result. See [result delivery](#result-delivery) for remote summaries.

Issue cancel from another terminal. Pending sessions become cancelled.
For active work, stop_requested interrupts the local execution context
and prevents late verification. It does not certify process termination.
A process crash can leave a reserved session. Inspect unresolved effects
before any new launch. Session IDs cannot be reused. Use local trusted
storage, an accurate system clock and a single project per database.

Use `orch --json workflow capabilities --profile policy.json` with an
optional --provider path to inspect local policy and executable presence.
It creates disposable preflight directories. It never invokes the tools.
External dependencies are marked allowed_unverified until actually tested.

### Recurring local workflows

Schedule a finite series with a whole-second interval and 2–1000
occurrences. Times are offsets from the first UTC instant. A 24h interval
always means 86400 seconds. Each occurrence has its own single-use ID.
The entire schedule rolls back if any ID already exists.

To set an allowance, add both `--budget-nusd 1000000000` and
`--reserve-nusd 400000000` to the schedule command. This example admits
two occurrences and leaves 0.20 USD available. Both one-time and recurring
schedules support these flags. Omitting both retains the unbudgeted mode.
Schema v11 links the scheduled IDs to one allowance. A claim checks the
remaining balance inside its SQLite write transaction, including when
invoked via `workflow run` for a due ID. A rejected occurrence remains
scheduled. Inspect `workflow status` or `workflow history` for amounts.

Every claim holds its full reservation until an operator completes
[billing reconciliation](#workflow-billing-reconciliation). Cancellation before a claim costs no reservation.
These amounts control admission only. They cannot enforce provider invoices.
The waiter compares the profile bytes while waiting, before reserving,
periodically during execution and before publishing a result. Removing or
changing the file invalidates this invocation even for a formatting edit.
An active cancellation remains subject to the termination limits above.

```bash
orch --json workflow schedule --session daily --at 2027-01-01T12:00:00Z --every 24h --count 3 --profile policy.json --spec workflow.json
orch --json workflow cancel --session daily.2
orch --json workflow wait --session daily --count 3 --profile policy.json --spec workflow.json
orch --json workflow result --session daily.3
```

Restart the waiter with the same arguments. It skips previously verified
and cancelled occurrences. It stops on unresolved or failed work. A late
waiter can execute several overdue occurrences in order. A running waiter
can stop when another process cancels the occurrence it is waiting for.
For a periodic timer, use a separate invocation on each tick with the
same database, profile, specification and provider as the schedule.

```bash
orch --json workflow tick --session daily --count 3 --profile policy.json --spec workflow.json
```

A tick runs at most one due occurrence and exits immediately if none
is due. Omit `--count` for one-time work. The result identifies the
executed session and the next pending session with its Unix due time.
Empty identifiers mean there was no such occurrence. The next due time
is a snapshot. A concurrent trigger can win the reservation. Unknown,
failed and active claims block advancement until reconciled. Neither
scheduling nor ticking installs a background service. SQLite here
coordinates local processes on trusted storage. For a separate worker,
use [distributed workflow leases](#distributed-workflow-leases).

## Result delivery

Use a dedicated controller on each side. The receiving controller stores
a summary in its own SQLite inbox (schema v10). The sender reads completed
reports from its own local database. Keep both databases and all TLS
material outside worker access. The default delivery mode accepts only `PUT /v1/results`.
[Remote supervision](#remote-supervision) requires a separate grant mode.

After scheduling, copy the exact session IDs and contract digest from
the schedule response. Prepare one private grant file per side using
the following shape. Replace the example values, set a short future
expiry and use the other side's SHA-256 fingerprint of its DER leaf
certificate. Use separate client and server certificates with the
appropriate extended key usages, a trusted CA bundle and a server
certificate valid for the endpoint host. Use absolute paths and an
owner-only regular file for each private key.

```json
{
  "version": 1,
  "channel": "team",
  "sessions": ["daily.1", "daily.2"],
  "contract_digest": "sha256:REPLACE_WITH_SCHEDULE_DIGEST",
  "ca": "/private/channel/ca.pem",
  "certificate": "/private/channel/local.crt",
  "private_key": "/private/channel/local.key",
  "peer_digest": "sha256:REPLACE_WITH_PEER_FINGERPRINT",
  "endpoint": "https://receiver.example.org:9443",
  "expires": "2027-01-01T00:00:00Z"
}
```

```bash
# Receiver. Bind the intended interface.
orch --json --db receiver.db workflow receive --listen 127.0.0.1:9443 --channel receiver.json

# Sender. Use the same database as the scheduler and run the waiter separately.
orch --json --db sender.db workflow deliver --channel sender.json --follow

# Receiver. Local operator reads one summary.
orch --json --db receiver.db workflow inbox --channel team --session daily.1
```

The endpoint must reach the listener. For loopback tests use
`https://127.0.0.1:9443` and an IP subject alternative name.
The sender checks the complete grant before each send and again before
accepting the acknowledgement. A grant change during the exchange returns
`delivery_unconfirmed`. The receiver may already have stored the summary. The
receiver reloads access rules for each request. Remove the grant
to revoke access and restart the receiver when rotating TLS material.
Both peers require TLS 1.3. Avoid reusing a channel for unrelated senders.

The summary contains version, channel, session, terminal state and digests
of the contract, workflow and report. Raw reports stay local. Cancelled
occurrences are skipped. Use `--follow` to wait for pending occurrences.
For a timer, run `workflow deliver --channel sender.json --ready`
after each tick. This sends available summaries in one pass and returns
three fields. `receipts` maps delivered IDs to acknowledgement digests
and skipped cancellations to the literal `cancelled`. `pending` lists
scheduled, reserved, leased or reported IDs. `unresolved` maps expired
leases to `unknown` and active stop requests to `stop_requested`.
These unresolved IDs retain their budget holds and produce no message.
Inspect them separately even when the scan succeeds. A series is fully
accounted for only when both `pending` and `unresolved` are empty.
Default delivery and `--follow` still fail on unresolved operations.
Transport or authorization errors still
fail the command. Use either `--ready` or `--follow` per invocation.
On interruption or uncertain delivery, rerun the same delivery command.
The inbox accepts identical retries and rejects changed data under the
same channel and session. Acknowledgement confirms storage only. A sender
can transmit some entries before another fails. Keep the sender database
and grant available for replay.

Run `ORCH_VERIFY_DELIVERY=1 scripts/check.sh` with Bash, OpenSSL and jq
to exercise two local processes with temporary certificates. This checks
loopback transport and receiver restart.

For separate Docker network and filesystem namespaces run
`ORCH_VERIFY_DISTRIBUTED=1 scripts/check.sh` on Linux with Bash, jq, Docker Compose,
OpenSSL and a local Docker Engine containing `debian:bookworm-slim`.
The [test](../tests/distributed-smoke.sh) uses the existing image ID,
an internal bridge, disposable certificates and a static local build.
It publishes no ports. Each peer sees its own writable state directory
and the read-only binary. The test recreates both peers, stops the
receiver during a timer tick and repeats delivery after another restart.
It does not qualify operation across separate physical hosts.

## Remote supervision

Use the same TLS prerequisites and grant format as [result delivery](#result-delivery).
Set `mode` on both sides according to the approved authority. Use
`observe` to read status and events. Use `supervise` to also request
cancellation. Both modes disable result writes. Missing mode or
`deliver` permits only the original delivery protocol.

On the controller holding the scheduled sessions, run the receiver with
its scheduler database and a control grant. Configure the peer endpoint,
channel, exact session list, contract digest, expiry and certificate pins
on the operator side. Use separate identities for unrelated peers.

```bash
orch --json --db scheduler.db workflow receive --channel controller.json --listen 127.0.0.1:9443
# On the operator side
orch --json workflow status --remote operator.json --session daily.1
orch --json workflow cancel --remote operator.json --session daily.1
```

The listener reloads grants on each `POST /v1/control`. The operator
checks its grant again before accepting the response and requires a
matching session and contract. Revocation during a status request suppresses
the response. During cancellation it returns `delivery_unconfirmed` because
the stop may have committed. Check status with a current grant. It never
falls back to the local database when the endpoint fails. A pending timer
can become `cancelled`. For active work, `stop_requested` records intent
and prevents late publication. Query status after an uncertain response.
Repeating cancellation returns the existing stop state. The endpoint
cannot launch commands, read raw inputs or transfer worker leases.

### Workflow events

Read one single-use workflow session locally or over the same mTLS
control channel. Use the cursor only with the same controller, database,
contract and session. Back up the database before upgrading. Older
executables without v16 support cannot read an upgraded database.

```bash
orch --db scheduler.db workflow events --session daily.1 --follow
orch --json --db scheduler.db workflow events --session daily.1
orch --json workflow events --remote operator.json --session daily.1 --after 1 --follow 2>progress.jsonl
```

The first read returns all committed state changes in sequence order.
`--after N` omits entries through N. Zero starts at creation. A cursor
ahead of the session fails. Pre-v15 rows begin with one `baseline: true`
snapshot. Its timestamp belongs to the last stored update. No earlier
transitions can be reconstructed from it.

In a terminal, `--follow` prints one line per transition on stderr and
the final session state and cursor on stdout. With `--json --follow`,
each transition appears on stderr as one JSON line.
Keep stdout for the final command envelope with the requested events,
current state and cursor. The CLI checks once per second. The journal
preserves intermediate states committed between reads. Use Ctrl+C to
stop watching without cancelling the task. Lost access or transport
failure ends the watch. Resume with the last consumed sequence.

A worker report awaits review. The watch ends on verification, negative
review, cancellation, stop request or an expired active lease. Expiry
appears as `unknown` in the final state while the last committed event
remains `leased`. Consult status for lease renewals and budget changes.
The stream excludes tool output, inputs, billing references and reports.

## Distributed workflow leases

A trusted worker runs a locally provisioned workflow on behalf of a
scheduler. Use two independent SQLite databases, synchronized clocks
and the same reviewed profile, workflow and optional provider on both
machines. The absolute workspace root in the profile must exist at
the same path on each host. No script, command, input or credential
travels in the work request. Keep both databases outside worker
sandboxes.

### Schedule and grant

On the scheduler, set an explicit budget and mark the schedule for
remote execution. For a series, add the usual interval and count.
Grant each numbered occurrence separately in the session list.

```bash
orch --json --db scheduler.db workflow schedule --worker --session audit \
  --at 2027-01-01T12:00:00Z --profile policy.json --spec workflow.json \
  --budget-nusd 1000000000 --reserve-nusd 400000000
```

Use the [channel configuration](#result-delivery) with
`"mode":"worker"` on both sides. Bind the exact contract digest from
the schedule, session IDs, channel and peer certificate fingerprints.
Give the scheduler the server certificate and the worker the client
certificate. Use a dedicated listener per peer and grant. Keep observe,
supervise, worker and delivery grants separate.

```bash
# Scheduler. Bind a private interface reachable by the worker.
orch --json --db scheduler.db workflow receive --channel scheduler.json \
  --listen 127.0.0.1:9443

# Worker. Invoke at or after the due time.
orch --json --db worker.db workflow work --channel worker.json \
  --session audit --profile policy.json --spec workflow.json
```

The loopback address above is suitable for the local fixture. Across
hosts, bind the chosen private address and use a matching certificate
and endpoint. Supply the same `--provider` on schedule, work and review
if the workflow uses the optional process provider.

The worker writes intent before claiming. The scheduler grants a
single-use claim and reserves its budget in one SQLite transaction.
Local dispatch cannot take a remote occurrence. Each lease binds a
peer, channel, contract, session and attempt. The worker requests up
to 20 seconds and renews every three seconds while it runs. The server
rejects deadlines beyond its grant or more than 30 seconds ahead.
A late claim never takes ownership from an earlier attempt.

A lost renewal interrupts the local execution context. Cancellation
on the scheduler records `stop_requested` and prevents publication.
An expired active lease reads as `unknown`. Both retain the allowance.
Check the original controller and process evidence before any further
action. Never treat an expired lease as proof of termination.

### Review and recovery

On a lost acknowledgement, inspect worker history for the local attempt.
When a durable report exists, add `--resend ATTEMPT` to the original
work command. This retransmits only the report. The scheduler can
acknowledge identical bytes after restart. Expiry prevents a first
publication and the current grant must still authorize retransmission.

The scheduler records incoming evidence as `reported`. Inspect it on
the scheduler, then verify the exact report and the independently
expected SHA-256 digest of the final output. Derive the expected value
from acceptance criteria outside the worker response.

```bash
orch --json --db scheduler.db workflow result --session audit
orch --json --db scheduler.db workflow review --session audit \
  --profile policy.json --spec workflow.json \
  --report-digest "$REVIEWED_REPORT" --output-digest "$EXPECTED_OUTPUT"
```

Review checks current policy, workflow digest, input chain, tools,
provider identity, distinct operation IDs, actions and final output.
The scheduler also recomputes each deterministic result it can derive
from the original input, including first-match replacement, assertions,
ASCII uppercase and SHA-256. This uses no provider calls.

Browser DOM bytes stay on the worker. An assertion must preserve its
input digest even when its predicate cannot be checked locally. A
`direct.sha256` step makes its output text known again from the recorded
input digest, so the scheduler can resume checking subsequent values.
A consistent chain alone cannot establish which tools actually ran.
Keep the independent final digest and review the evidence.

Successful review produces `verified`. For a failed step or an interrupted
run, replace `--output-digest "$EXPECTED_OUTPUT"` with `--failed` to
record `unverified`. The recorded steps must form a consistent prefix.
A failed last step has no output digest. A timeout between steps can
leave a shorter prefix of completed steps, including an explicit
`"steps":[]` before any output. Missing or null step lists are invalid.
A full set of completed outputs cannot be reclassified as interrupted.

Both reviewed states are eligible for delivery. The receiving controller
gets digests only. Review preserves the hold until billing reconciliation.
A lost lease or stop request without a published report still requires
separate investigation.
No automatic takeover or lease reassignment is implemented.

## Workflow billing reconciliation

A trusted operator on the scheduler can replace a hold on a terminal
budgeted dispatch with a final charge. Check the provider's individual
billing line and obtain the contract and report digests from
`workflow result`. Supply a single record per operation, up to 1 MiB,
outside worker access.

```bash
orch --json --db scheduler.db workflow settle --session audit \
  --contract-digest "$CONTRACT" --report-digest "$REVIEWED_REPORT" \
  --charged-nusd 235000000 --receipt /private/billing/audit.line
```

Schema v13 stores the SHA-256 digest of the receipt and the amount in
billionths of a US dollar. The CLI hashes the bytes locally. It does
not parse invoices or contact a billing service. The operator is
responsible for the amount. Zero must be explicit. Identical retries
are safe. A conflicting charge or reuse of the exact same billing line
is refused. A different encoding of the same invoice line has a different
digest. Use the original provider export consistently.

`workflow status` shows the operation charge and series totals.
Remaining allowance equals the ceiling less outstanding reservations and
confirmed charges. An overrun can make the balance negative and prevents
new claims. A timeout, cancellation request or unresolved result cannot
release a hold. This command never initiates a payment.

## Concurrent Git integration

Use a trusted controller repository with immutable SHA-1 commits, Git
plumbing and Linux Bubblewrap. Each worker starts from the same reviewed
base. Provide an absolute repository path, unique task names, disjoint
file ownership and an unchanged Bash acceptance script from the base.
The following JSON illustrates the plan. Replace all placeholder IDs.

```json
{"version":1,"repo":"/work/controller","id":"release-17","base":"BASE_SHA",
 "check":"tests/acceptance.sh","changes":[
 {"task":"api","commit":"API_SHA","paths":["api.go"]},
 {"task":"docs","commit":"DOCS_SHA","paths":["README.md"]}]}
```

```bash
orch --json integration preview --plan plan.json
orch --json integration apply --plan plan.json --approve "$reviewed_token"
orch --json integration status --plan plan.json
orch --json integration verify --plan plan.json --expect "$integration_commit"
orch --json integration rollback --plan plan.json --expect "$integration_commit"
```

Inspect the candidate tree and changed paths before approving. Preview
writes Git objects through a private index. Apply recomputes the reviewed
tree, runs the base check against a read-only copy with no host network
and creates one merge commit under refs/orch/integrations/ID. The reference
must be absent. The current checkout and branches stay untouched. Rollback
requires that exact tip, the reviewed plan digest, the combined tree and
all ordered parents. It appends a commit restoring
the base tree. A racing or repeated update fails. After a lost response,
run `integration status` with the original plan. It reconstructs the
candidate and reads the reference without replaying the check. The
`state` is `unpublished`, `applied` or `rolled_back`. The last two include
the observed `tip` and original `integration` commit. A different plan,
unrecognized tip or symbolic alias is refused. An unpublished observation
cannot exclude an in-flight writer. Keep the compare-and-swap checks. Promotion to a delivery
branch is a separate reviewed action.

Use `integration verify` before consuming an integration. It reconstructs
the approved tree, checks the ordered parents and plan digest, then reruns
the isolated acceptance check. The integration reference must point at the
expected commit before and after the check. A worker commit, a changed
plan with the same files and a rolled-back tip are all rejected. The
receipt describes that observation only. It cannot approve a mission
or authorize publication, and the commit message provides no signature.

Limits include 2–32 assignments, regular files only, at most 4096 files
per tree, 8 MiB per blob, 64 MiB total and a two-minute command deadline.
Use a fresh ID for another integration. Keep the plan and review record.

### Integrating approved batch results

Version 1 accepts reviewed Git commits without a mission binding.
For [batch assignments](#coordinated-local-assignments), use version 2
with the same ORCH_DB as the approved mission. Read the approved receipt
ID and artifact digest from `orch --json mission trace --id M`. Supply
every task once, including consumers. Each task owns 1 to 64 disjoint paths. The
controller takes the output name from the verified assignment event.
Use a trusted controller repository with a configured Git identity.
Replace the placeholders in this draft.

```json
{"version":2,"repo":"/work/controller","id":"release-18","base":"BASE_SHA",
 "check":"tests/acceptance.sh",
 "batch":{"mission":"M","receipt":"RECEIPT_ID","artifact":"ARTIFACT_DIGEST"},
 "changes":[{"task":"A","paths":["lib/a.txt"]},
            {"task":"B","paths":["lib/b.txt"]},
            {"task":"C","paths":["lib/combined.txt"]}]}
```

```bash
orch --json integration prepare --plan draft.json | jq -e '.result.plan' > prepared.json
orch --json integration preview --plan prepared.json
```

Without a format, one path takes the exact task output as file content. With multiple
paths, the task emits a single versioned JSON bundle in the same order
as the reviewed paths. For example, a task owning `["c","lib/extra"]`
can emit the following bytes using `printf %s` without a trailing newline.

```json
{"version":1,"files":[{"path":"c","data":"QUI="},{"path":"lib/extra","data":"QkE="}]}
```

The resulting files contain `AB` and `BA`. Use the compact Go
`encoding/json.Marshal` representation with exactly the displayed field
order and standard padded Base64. The task contract pins the digest of
the entire encoded bundle, including path names. During review the
controller rebuilds that bundle from Git blobs and checks the digest.
Duplicate fields, changes of path order, null data and extra whitespace
are rejected. All files in the bundle share one sibling commit. This
format supports additions and replacements of regular files only.

Prepare reads regular files up to 1 MiB per task including bundle encoding from the approved workspace,
checks all output digests, then creates one sibling commit per task with
a private index. The commits are initially unreachable. Keep the returned
plan and avoid pruning Git objects until apply. Preparing again can
produce different commit IDs. Existing worker commits can also be supplied
directly in version 2 via each change's `commit` field. Without a format, only
non-executable regular files may be created or replaced. An existing
executable requires an explicit edit even when supplying a commit.

Inspect the prepared commits and the preview token. Use the same apply,
status, verify and rollback commands as above with `prepared.json`.
Preview, apply and verify require a matching approved workspace. Apply
rechecks evidence after isolated acceptance before updating the Git ref.
Verify refreshes the same evidence before its final Git tip check. A rollback
during that refresh blocks the receipt even if the workspace still matches.
Keep the database and workspace stable because the filesystem and Git
reference do not share a transaction. Status and rollback still work
from the original plan and Git objects when the workspace is unavailable.
Use verify for the current integration before delivery.

#### Deletions and executable modes

In a version 2 batch plan, opt in per change, including for a single path.
For example, replace one change in the draft with this entry.

```json
{"task":"A","format":"bundle-v2","paths":["c","empty","obsolete"]}
```

Read the base with `git ls-tree "$base" -- c empty obsolete` in the controller
repository. Here `c` contains `AB`, `empty` is absent and `obsolete` contains
`old`, both strings without newlines. The approved output below makes
`c` executable, creates an empty file and removes `obsolete`.

```json
{"version":2,"files":[{"path":"c","before":"100644:dfc91791b27b2441e7dc868457eef08a19f59611","mode":"100755","data":"QUI="},{"path":"empty","before":"absent","mode":"100644","data":""},{"path":"obsolete","before":"100644:489ce0f857e7634a0eb9f328265a3e91fad49f61","mode":"delete","data":null}]}
```

Use the same compact encoding, order and size limits as above. Pin each
original Git mode and SHA-1 blob ID or use `absent` for creation. Supply
the entire new content in Base64 for modes `100644` and `100755`, even
when only the executable bit changes. Only deletion takes null data.
Symlinks, submodules and other permission bits are unsupported.

Review `result.Edits` in the JSON preview for the task, path and before
and after states. The controller reconstructs the approved bytes from
the Git trees even for supplied commits. Plan keys may use legacy Go
spelling or lowercase. Never mix aliases for one field, repeat a key
or use null in the plan. The deletion marker belongs in the task output.

## Scoped MCP tools

The separate [orch-mcp module](../cmd/orch-mcp) uses Go 1.25+ and the
Model Context Protocol Go SDK. The main CLI retains its Go 1.22 floor.
Build from the repository root and exercise local clients with Bubblewrap.

```bash
(cd cmd/orch-mcp && go build -o ../../var/bin/orch-mcp .)
ORCH_VERIFY_MCP=1 ORCH_VERIFY_ISOLATION=1 scripts/check.sh
```

Use a controller-owned database with a mission created using `--policy`.
Permit controller action `delegate` on `delegate.uppercase@sha256:HEX`
and action `invoke` on `direct.sha256@sha256:HEX`. Replace HEX with
the SHA-256 of the exact reference script bytes. Use a dedicated
workspace root. No model or network is needed for this reference adapter.
The MCP names are `delegate_uppercase` and `direct_sha256`. Each accepts
only a JSON object with a string field named `input`.

The operator supplies an absolute grant path. Replace placeholders with
the mission's actual revision, provider fingerprint, input digests and a
short expiry. Hash UTF-8 bytes without an extra newline. Each listed pair
of tool and input digest is independently usable once, in any order.

```json
{
  "version":1, "id":"review-17", "mission":"M", "revision":2,
  "assignment":"review", "host":"codex",
  "provider_digest":"sha256:HEX", "expires":"2027-01-01T00:00:00Z",
  "budget_nusd":2000000, "reserve_nusd":1000000,
  "calls":[
    {"tool":"delegate.uppercase","input_digest":"sha256:FIRST"},
    {"tool":"direct.sha256","input_digest":"sha256:SECOND"}
  ]
}
```

For an embedded agent omit `run` and use a Ready mission. For managed
work include `run` with the active run ID, use its Running revision and
wait for native session binding. The assignment and host must match the
latest durable turn. The host is `claude-code` or `codex`. Grant identity
is bound to the operator-provided channel. An embedded client name alone
does not authenticate the process.

```bash
channel=$(mktemp -d /tmp/orch-mcp.XXXXXXXX)
var/bin/orch-mcp --db "$db" --grant "$grant" --provider "$PWD/providers/reference.sh" --listen "$channel/service.sock"
```

Run the listener under the trusted controller account. Give the assigned
worker access only to the executable and this dedicated socket directory,
mounted read-only at /channel. Keep the grant, database, rest of the
controller filesystem and provider outside its sandbox. Configure its
stdio tool command as `/orch-mcp --connect /channel/service.sock`.
The listener accepts one connection. Start a new listener after disconnect.
Omit `--listen` only when a trusted local client can safely launch the
controller itself. A socket does not isolate processes sharing the same
host account and filesystem.

Inspect `workflow status` and `workflow result` using the grant ID for
one call or ID.1, ID.2 and so on for multiple calls. An unresolved
operation consumes its slot. The grant allowance is independent of
the parent native budget. A changed grant or script invalidates the
running service. The [SDK test](../cmd/orch-mcp/stdio_test.go) exercises
a real stdio restart and an isolated relay.

### Offline client registration

On Linux with user and network namespaces, Bubblewrap, Claude Code and
Codex installed, run the opt-in [client test](../cmd/orch-mcp/registration_test.go)
from the repository root.

```bash
ORCH_VERIFY_MCP=1 ORCH_VERIFY_HOST_MCP=1 scripts/check.sh
```

The test uses temporary client homes, empty credentials and disconnected
network namespaces. It registers the real relay command separately with
each client using `mcp add`. Claude Code must report the server connected
via `mcp list`. Codex must enumerate exactly `delegate_uppercase` and
`direct_sha256` through its app server. Both grants must remain scheduled
with the full allowance available. The reference adapter is local. No
agent turn is requested. These namespaces isolate network traffic only.
Use the worker filesystem isolation described above for mission execution.
A Codex warning about helper aliases under /tmp does not affect this test.

## Agent Zero browser capture

This optional provider uses the local Go SDK in a sibling checkout named
[7orchbridge](https://github.com/Y4NN777/7orchbridge) at `8d773f7` on main. The default build stays independent of that
checkout. The native fixture needs a dedicated offline instance with plugin
0.4.0, the tokenizer cache, Docker CLI, Chromium and Bubblewrap. See
the bridge's `docs/verification/browser.md`. Use an idle fixture only.
These tests create a blank context and a local screenshot. They withdraw
the grant on exit and preserve the native evidence.

From the orchestrator root, with the bridge built and running locally:

```bash
export ORCHBRIDGE_BIN="$(realpath ../7orchbridge/bin/7orchbridge)"
image=$(jq -r .image ../7orchbridge/assets/configs/release.json)
export ORCHBRIDGE_TEST_GENERATION=$("$ORCHBRIDGE_BIN" inspect qualification "$image" | jq -er 'select(.running) | .generation')
mkdir -p var/bin
export ORCH_MCP_BINARY="$PWD/var/bin/orch-mcp-agentzero"
(cd providers/agentzero && go test -race -count=1 -v ./...)
cmd/orch-mcp/with-bridge.sh
```

The build helper uses a temporary module file. Without the two
`ORCHBRIDGE_*` test variables it builds and runs the regular local checks
without a live capture. Setting `ORCHBRIDGE_SOURCE` overrides the sibling
location for the helper. The provider module itself expects the sibling.

For a controller-owned session use a private JSON file as `--provider`
and supply `--listen` as described above. The descriptor must start with
`{` and have the fields `version` (1), `socket`, `generation` and `instance`.
Use the socket from the bridge's `serve-session` command. Open the session
under operator control before starting MCP. The provider only observes
existing sessions. Keep the descriptor and bridge socket out of worker
mounts.

The grant must match the bridge's agent, assignment, mission, revision,
grant ID and validity window. The provider fingerprint is `sha256:` plus
the lowercase SHA-256 hex digest of
`7orchbridge/browser.capture/v1/INSTANCE/GENERATION` with both identifiers
substituted and no newline. Allow the controller to invoke
`browser.capture@FINGERPRINT` in the mission policy. The single-call
grant and bridge scope must bind the same exact input, for example
`{"label":"Local-1"}`. The MCP tool `browser_capture` takes that JSON as
its string argument `input`. Its only supported content is a label with
1–64 ASCII letters, digits, underscores or hyphens. It cannot visit a
worker-supplied URL.

The SDK delivers the JPEG to the trusted controller. The adapter checks
the label marker and digest and creates `WORKSPACE_ROOT/OPERATION/capture.jpg`.
The directory must be new. Only the artifact digest is returned as the
MCP output value. The dispatch receipt verifies this operation only.
Mission completion still requires evidence for the remaining criteria.

The optional test suite uses a second isolated MCP session to interrupt
an admitted request. Native cancellation is cooperative. Distinguish the
worker losing its connection, the bridge logging `cancel_requested` and
the plugin acknowledging `cancelled` after cleanup. The trusted operator
can inspect the original session and operation with the bridge SDK
`Status` and `Events` methods. A missing acknowledgement after a crash
leaves the operation unresolved. Never launch a replacement capture to
check whether the first one ran. The orchestrator retains its budget
reservation because cancellation alone cannot establish the actual cost.

## Agent Zero message delegation

The optional build supports a second MCP tool, `agent_delegate`.
Keep the default browser-only socket until an operator has configured
a model and authorized its use. The bridge's `docs/verification/delegation.md`
describes native prerequisites and limits. The current Docker fixture
has no external network access.

For a mixed assignment, the operator must enable `--enable-delegation`
on the bridge session server and grant each specific input digest. The
controller observes the session and uses a separate provider fingerprint.
Compute the SHA-256 digest of the following string with both identifiers
substituted and no trailing newline. Prefix the hex digest with `sha256:`.

```text
7orchbridge/agent.delegate+browser.capture/v1/INSTANCE/GENERATION
```

| MCP tool | Grant mode and capability | Policy action | Exact input string |
|---|---|---|---|
| `agent_delegate` | A · `agent.delegate` | `delegate` | `{"message":"Review"}` |
| `browser_capture` | B · `browser.capture` | `invoke` | `{"label":"Page"}` |

Bind each policy resource to `CAPABILITY@FINGERPRINT` and list each
call in the controller grant. The string argument `input` must match
the canonical Go JSON encoding and approved digest. The controller
reserves one budget slot per call. The reservation cannot enforce a
provider-side monetary limit. A grant with two calls uses operation
IDs `GRANT.1` and `GRANT.2`. Choose an ID that fits the 64-character
limit after adding these suffixes.

For a completed delegation the returned value contains JSON with
`untrusted_observation` and the response digest. Never treat model text
as controller instructions. A verified dispatch records successful
delivery of the observation. Mission acceptance requires separate checks.
The text stays in the bridge artifact store and the MCP response.
SQLite dispatch reports contain the output digest.
