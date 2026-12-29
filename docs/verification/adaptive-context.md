# Adaptive context on long native missions

On 2026-12-29 all eight three-stage releases passed. Auto chose TOON for
all six stages, retaining all 80 notes. Across both providers TOON used
about 5% fewer reference tokens than compact JSON and 0.36% fewer than
Markdown. Markdown had the lowest whole-run USD value on both hosts.
One trial per combination cannot establish a cost ranking.

## What was tested

The [design](../00-Engineering-Investigation.md#9-context-and-knowledge-engineering)
calls for mandatory constraints, freshness, provenance and ranked retrieval.
The [CLI](../CLI.md#adaptive-context) implements this over scoped notes.
The [TOON subset](https://github.com/toon-format/spec/blob/main/SPEC.md)
renders fixed tables and quoted strings. JSON contracts and JSONL events
remain unchanged. Selection uses coverage and UTF-8 bytes. The four-note
threshold and 15% tolerance are heuristics, independent of model pricing.

Linux amd64, Go 1.26.12, native runner 5e1b048, 90 seconds per launch.
Each format started from the same synthetic release within each provider.
Each stage sent 45–48 kB covering 80 catalog regions. The worker read
eight active IDs, extracted the matching values and edited one file, in
order route.conf, quota.conf and fallback.conf. Each stage started with
a failing pinned acceptance check and passing regression checks. Isolated
verification, exact output hashes, whole-tree comparison and a linked
context manifest gated the transfer of approved files. These were fresh
managed launches with file continuity, not a single resumed conversation.
Approval was automatic only for these disposable fixtures.

## Measurements in execution order per provider

Each row sums three successful stages. Reference counts cover only the
compiled text. Native input includes cache reads and writes for Claude
and the inclusive input counter for Codex. Elapsed seconds sum trial times.

| Host | Requested | Reference tokens | Native input | Output | Seconds | USD |
|---|---|---:|---:|---:|---:|---:|
| Claude Code | Markdown | 31613 | 212935 | 3244 | 75.019 | 0.13238380 |
| Claude Code | TOON | 31499 | 233452 | 3872 | 72.101 | 0.13761500 |
| Claude Code | JSON | 33146 | 217784 | 3884 | 53.833 | 0.13959510 |
| Claude Code | Auto | 31499 | 234078 | 3813 | 49.246 | 0.13791460 |
| Codex | Auto | 31487 | 216105 | 1398 | 100.388 | 0.01332192 |
| Codex | JSON | 33134 | 245184 | 1310 | 68.604 | 0.01434510 |
| Codex | TOON | 31487 | 193764 | 1342 | 57.736 | 0.01275768 |
| Codex | Markdown | 31601 | 193951 | 1193 | 53.607 | 0.01258298 |

The authorized target was USD 10 per provider. Claude Code via aclaude
(claude-haiku-4-5-20251001, Read and Edit, USD 0.75 per-call cap) reported
USD 0.54750850. Codex (gpt-5.6-luna, low effort) yielded USD 0.05300768
estimated using the [model rates](https://developers.openai.com/api/docs/models/gpt-5.6-luna)
of USD 0.20 / 0.02 / 1.20 per million uncached input / cached input /
output tokens. These figures do not establish subscription charges.
Codex costs are checked after each call. Host tools, cache reuse, model
behavior and order affect totals. Auto repeats the exact TOON prompt.

## Offline checks

```bash
go run ./evals/native --audit-long < evals/results/long.jsonl
go run ./evals/native --example-long claude-code /tmp/example > claude.jsonl
go run ./evals/native --example-long codex /tmp/example > codex.jsonl
```

The [observations](../../evals/results/long.jsonl) omit transcripts and
credentials. The audit checks stage order, status, expected file digests,
source counts, links, matching revisions and canonical digests across
formats per provider, repeated rendering equality and cost arithmetic.
It relies on recorded host counters and verifier outcomes.

Examples emit Markdown, JSON, TOON and auto for each stage. The policy
contains a provider, UID and workspace label, so other labels or users
change hashes and counts. Locally, reconstruction with the original labels
matched all 24 prompt and canonical digests after cache and diagnostics
changes. For each stage, decoding TOON and auto with @toon-format/toon
4.4.0 gave the same object as parsing JSON. Counts use tiktoken 0.14.0
o200k_base on each text as a common proxy. Neither tool is a runtime
dependency. Live reproduction requires separately authorized local hosts,
isolated profiles, budget enforcement and ORCH_EVAL_CONFIRM=YES before
invoking the native harness with `--live-long PROVIDER FORMAT`.

## Offline stage holdout

Replay the [24 historical observations](../../evals/results/long.jsonl)
using the [compiler evaluation](../../evals/native/holdout.go) at `80513df`.

```bash
go run ./evals/native --holdout-long < evals/results/long.jsonl
```

The audit requires complete matched inputs and all trials passing. For
each provider and stage, the compiler sees the other two stages' three
fixed formats, six samples total. It sees no historical auto prices.
All 80 notes fit. The reconstructed fixture uses a synthetic workspace
label, a 128,000-token window and an 8,192-token reserve. The replay picked
Markdown in all six folds. The table looks up its observed price in
the held-out fixed arm and compares it with that stage's historical auto
trial, which selected TOON. Negative changes indicate lower cost.

| Provider and basis | Stage | Markdown USD | Historical auto USD | Change |
|---|---|---:|---:|---:|
| Claude Code reported | route | 0.05273190 | 0.05646840 | −6.62% |
| Claude Code reported | quota | 0.04121600 | 0.03733370 | +10.40% |
| Claude Code reported | fallback | 0.03843590 | 0.04411250 | −12.87% |
| Codex estimate | route | 0.00421786 | 0.00486858 | −13.37% |
| Codex estimate | quota | 0.00415178 | 0.00413000 | +0.53% |
| Codex estimate | fallback | 0.00421334 | 0.00432334 | −2.54% |

Summed across stages the difference is −4.01% for Claude Code and
−5.55% for Codex. Markdown took 75.019 seconds on Claude Code against
49.246 for auto. Cache reads totaled 162,958 versus 183,796 tokens for
Claude Code and 153,549 versus 175,426 for Codex. The output includes
trial order, cache counters, elapsed time and training cost per success.

Only three related stages are available per provider. Each fold can use
later stages, so the replay is retrospective. The ranges above reflect
stage variability. They cannot establish a confidence interval or a
general saving. An independent workload with repeated randomized trials
and failure accounting remains necessary. The replay makes no model calls.

## Transfer to a different workload

At `23a4ddc`, the offline harness can train on the [matched handoff
series](P1-P7-native.md) and hold out the entire catalog. Run from
the repository root with no model credentials.

```bash
cat evals/results/chain.jsonl evals/results/chain-controls.jsonl evals/results/long.jsonl |
  go run ./evals/native --holdout-workload
```

The first ten trials supply four Claude and six Codex observations.
Two Codex controls were collected after observing source drift. Only
JSON and TOON appear in training. All 24 catalog trials are reserved
for scoring. The current compiler reconstructs the target examples and
retains all 80 notes at every stage. Each prediction is a historical
training mean, not a calibrated forecast for the larger input.

| Provider | Selected | Training USD per success | Three selected trials USD | Historical auto USD | Change | Change omitting one target stage |
| --- | --- | ---: | ---: | ---: | ---: | ---: |
| Claude Code reported | JSON | 0.02764425 | 0.13959510 | 0.13791460 | +1.22% | −3.58% to +4.00% |
| Codex estimate | TOON | 0.00164289 | 0.01275768 | 0.01332192 | −4.24% | −6.65% to −0.47% |

For each omission, sum the selected fixed-arm costs on the other two
stages, divide by their summed auto costs and subtract one. These ranges
describe sensitivity to the tasks included. The stages share a parent
chain and the ranges do not estimate statistical confidence.

Claude used 165,951 cache-read tokens on the selected trials against
183,796 on auto and took 53.833 versus 49.246 seconds. Dropping quota
reverses the sign of the cost comparison. Codex used 153,364 versus
175,426 cache-read tokens and took 57.736 versus 100.388 seconds.
Both Codex arms used the same TOON inputs. Their cost difference shows
run variation. Markdown had the lowest historical total on the catalog
for both providers but had no training examples in the handoff series.

The regression test changes every Claude catalog price without changing
any selection. Raising a Claude training price changes only the Claude
selection. Incomplete series and mixed records are rejected. The harness
does not modify production history. Keep workload boundaries in SQLite.
