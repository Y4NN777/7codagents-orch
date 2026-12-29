# Matched native trials (FR17)

[The offline comparison](../docs/verification/P0.6-mixed.md) exercises
a simulated child. [The native record](../docs/verification/P0.6-native.md)
uses actual edits from Claude Code and Codex. Summaries consume only local
records. They require no sign-in and make no provider calls.

```bash
go run ./evals/native --summary < evals/results/claude-code.jsonl
go run ./evals/native --summary < evals/results/codex.jsonl
ORCH_VERIFY_ISOLATION=1 go test ./evals/native
```

Each trial needs a positive duration in milliseconds. Successful trials
require a digest with the prefix `sha256:` and 64 lowercase hexadecimal
digits. Failed trials may omit the digest if no file was produced. Invalid
records stop the comparison before any summary is written.

## Running a new experiment

Each live invocation can spend money. Obtain fresh permission and a budget.
Use an isolated Linux environment, system bubblewrap and a fresh private
parent directory. Set ORCH_EVAL_ROOT to the **same absent absolute child**
of that parent for every invocation. The runner creates and removes that
child. The tracked workspace marker includes the source path. A new parent
changes the commit hash. Run sequentially from the repository root.

Configure only the selected provider. Keep all credentials outside the
source, trial root and exported records. Never run on an arbitrary checkout.

- For Codex, set ORCH_CODEX_HOME to a temporary private profile with the
  local sign-in and exactly this config.toml, including a final newline.
  Set ORCH_CODEX_STATE_ROOT to a separate private directory. The adapter
  creates disposable state per invocation.

```toml
model = "gpt-5.6-luna"
model_reasoning_effort = "low"
```

- For Claude Code, provide a trusted claude launcher on PATH. Pass version
  probes through. For launches append the following options. Supply a fresh
  signed-in temporary HOME writable under the isolation boundary. The
  adapter requests acceptEdits. Never bind the operator's whole home writable.

```text
--model claude-haiku-4-5-20251001 --max-budget-usd 0.75 --tools Read,Edit --allowedTools Read,Edit --strict-mcp-config --setting-sources user
```

Build with `go build -o var/bin/native-trial ./evals/native`. The command
below runs **one** trial after both opt-ins. Set provider to claude-code or
codex and arm to direct or managed. Record stdout even on failure.

```bash
ORCH_EVAL_CONFIRM=YES var/bin/native-trial --live "$provider" "$arm"
```

Inspect the result and budget before each new call. Use direct, managed,
managed, direct order for each provider. Keep exactly four JSON records per
file. Preserve unmatched attempts separately. A missing usage counter cannot
be priced. The harness does not enforce cumulative billing limits. The
summary expects the documented settings, a single provider and one Git
baseline. Retain the launcher versions and model settings with the results.

## Context and restart evidence

The four-record format above applies to the P0.6 comparison. The later
[handoffs](../docs/verification/P1-P7-native.md), [long inputs](../docs/verification/adaptive-context.md),
[session comparisons](../docs/verification/session-context.md) and
[restart trials](../docs/verification/durable-context.md) use separate
protocols. Replay historical records from the repository root.

```bash
go run ./evals/native --audit-restarts < evals/results/restarts.jsonl
go run ./evals/native --holdout-long < evals/results/long.jsonl
cat evals/results/chain.jsonl evals/results/chain-controls.jsonl evals/results/long.jsonl |
  go run ./evals/native --holdout-workload
go run ./evals/native --learn catalog < evals/results/long.jsonl
go run ./evals/native --learn catalog-session < evals/results/sessions.jsonl
```

These commands read existing measurements. A new live restart requires
a separately provisioned [controller key](../docs/CLI.md#durable-controller-restart),
a persistent private profile, explicit consent and a budget. The controller
can select a format from a reviewed history. Preserve failed attempts and
keep estimated charges separate from reported charges.

The [eight-hour comparison](../docs/verification/endurance.md) covers
both providers with three fixed renderings and one adaptive recovery.
Run `go test ./evals/native -run '^TestEnduranceEvidence$' -count=1`
to reconstruct the 28 recorded turns offline.
