# Native restart evidence, 29 December 2026

Two complete five-turn releases passed. Every turn used a new controller
process. In each complete series the native identity stayed constant.
The interruption is the UTC interval from turn two finishing to turn three
starting, with no controller running for that release.

| Series | Passed / attempted | Interruption | Compiled tokens | Sum of USD readings |
|---|---:|---:|---:|---:|
| Codex | 5/5 | 2 h 02 m 02 s | 16491 | 0.05980702 |
| Claude Code | 5/5 | 2 h 01 m 38 s | 16491 | 0.58865780 |
| Claude Code interrupted | 2/2 | incomplete | 11908 | 0.14076420 |
| Codex pilot | 0/1 | stopped | 10439 | 0.00435408 |

The host machine booted at 09:18 UTC between the first two Codex turns
and the last three. The Codex rollout and controller snapshot survived.
Claude Code's first disposable profile in /run did not. Its first two
successful turns are retained separately. A fresh profile on persistent
storage was used for the completed Claude series. That series establishes
controller restart across the idle interval. Another machine reboot was
not performed. The Codex pilot produced eight literal REGION keys.
The revised instruction used a fictional example. Expected files stayed
identical. No failed attempt was automatically replayed.

## Protocol

Linux amd64, Go 1.26.12, Bubblewrap and dedicated local provider profiles.
Initial pilot and interrupted Claude runs used 4534a92. Corrected Codex
turns one and two used eaacc67. Remaining turns and the complete Claude
series used 7d92fda. Each release starts with 80 catalog rows, prioritizing
the eight active regions. Each subsequent prompt repeats the eight active
rows. The five edits cover routing, quotas, fallback and two corrections.
Every turn checked the exact file and whole workspace before checkpointing.
The graph and history selectors were verified separately from this fixed
replay policy. No background model activity was required during the gaps.

Claude Code via aclaude used claude-haiku-4-5-20251001 with Read and Edit
and a USD 0.65 per-invocation limit. Codex used gpt-5.6-luna at low effort.
Using the [session benchmark rates](session-context.md), all attempts
total USD 0.729422 reported and USD 0.06416110 estimated respectively.
The authorized budget was USD 10 per provider. Aggregate counters may
overlap. Figures do not establish invoiced amounts or long-run reliability.

## Reproduction

```bash
go run ./evals/native --audit-restarts < evals/results/restarts.jsonl
go test -race ./internal/continuity ./internal/contextpack ./internal/knowledge
```

The [records](../../evals/results/restarts.jsonl) contain timestamps,
process IDs, fingerprints and counters. The offline audit checks recorded
identity and chronology and recomputes the prompts, artifacts and workspace
digests, including modes for the 077 umask. The machine boot time was
observed separately. The audit cannot attest the host clock or provider bill.

For an independently authorized experiment run the native harness with
`--live-restart PROVIDER TURN` in a new process for each turn from 1 to 5.
Use the same private ORCH_EVAL_ROOT (initially absent), a persistent
isolated Claude profile or a pinned Codex state source, ORCH_EVAL_CONFIRM=YES,
and independent budget controls. Wait at least two hours after turn two.
The historical audit expects the published series order including pilots.
Never publish private snapshots or provider homes. See the
[controller contract](../CLI.md#durable-controller-restart).

## Other checks

The two historical economic datasets produced 61 observations. With the
catalog history the CLI selected Markdown for both model labels. This
checks data flow and selection on existing evidence, not out-of-sample
savings. pySHACL 0.40.2 with RDFLib 7.6.0 validated two complete 56-triple
exports of an isolated batch before and after file drift. Removing usage,
generator, criterion or digest edges led to rejection in all eight controls.
