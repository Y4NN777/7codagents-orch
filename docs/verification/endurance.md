# Eight-hour native recovery · 29 December 2026

Claude Code Haiku 4.5 and Codex GPT-5.6 Luna each ran three fixed
three-turn releases and one five-turn adaptive release on the same
synthetic catalog. Each invocation used a fresh controller process.
The adaptive controller stopped after staging the verified second turn,
before finalizing its checkpoint. Turn three recovered the staged result
and resumed the same native session without repeating turn two.

| Provider | Second turn finished UTC | Third turn started UTC | Gap | Recovery |
|---|---|---|---|---|
| Claude Code | 12:21:28.137 | 20:21:33.786 | 8 h 00 m 05.649 s | Confirmed |
| Codex | 12:22:33.066 | 20:22:38.411 | 8 h 00 m 05.345 s | Confirmed |

This exercises the native evaluation harness and protected controller
files. It does not exercise the later SQLite mission integration. No
dedicated VM was available. Only controller processes were restarted.
A local result parser initially expected a missing optional field.
Continuing at turn two preserved both first turns.

## Cost observations

The fixed formats cover the same three targets. Claude used Markdown,
JSON and TOON in that order. Codex reversed the order. The measurements
include cache effects. Each format has only one session per provider.
The USD columns sum reported Claude readings and estimated Codex usage
separately. A resumed reading may include prior usage. These are budget
observations, not invoices.

| Strategy | Compiled tokens, turns 1–3 | Claude USD, turns 1–3 | Codex USD, turns 1–3 |
|---|---:|---:|---:|
| Markdown | 13,520 | 0.22217150 | 0.02661728 |
| JSON | 14,213 | 0.23541160 | 0.02441798 |
| TOON | 13,486 | 0.22012410 | 0.02548342 |
| Adaptive | 31,572 | 0.37898910 | 0.03726372 |

TOON used the fewest compiled tokens among the fixed formats. Its
Claude reading was lowest, while JSON had the lowest Codex estimate.
The adaptive strategy sent all 80 records for each of the first three
turns. The fixed formats used focused follow-ups. All produced the
same workspace digests at corresponding turns. This run shows higher
adaptive cost over those three turns. It cannot isolate a format effect
from differences in context selection or the long interruption.

Both adaptive sessions used TOON three times and then reused 72 records
on each remaining turn. Claude selected TOON then Markdown. Codex
selected JSON then TOON. The five-turn adaptive readings totaled
0.88789110 and 0.09509168 USD respectively. Across all 14 turns per
provider the readings were 1.56559830 USD for Claude and 0.17161036
USD for Codex, each under the authorized target of 10 USD.

## Independent checks

All 28 calls passed their file checks. The [replay](../../evals/native/endurance_test.go)
failed with the missing record file, then with incomplete evidence at
turn three. With the complete [records](../../evals/results/endurance.jsonl)
it passed on Linux amd64 with Go 1.26.12 and race detection. It checks
distinct process IDs, session continuity, UTC gaps, staging and recovery,
reconstructs prompts from earlier observations and compares expected
file and workspace hashes. It recalculates the Codex estimate with the
[harness rates](../../evals/native/session_run.go). Provider counters,
timestamps and recorded identities are observations. The replay
requires no provider access.

```bash
go test -race -count=1 -v ./evals/native -run '^TestEnduranceEvidence$'
```

## Replaying the corrected selector

The original ledger pooled first turns and complete resends under
`full`. With nine fixed turns, each format had one first turn. The
first adaptive turn provided a second TOON sample. On the old selector
that made a complete resend eligible at turn two without any prior
resend evidence. An archive of `1ff2775` reproduced zero reused records
with two launch samples. Training only on the nine fixed turns missed
the regression. The session importer similarly grouped 11 starts and
9 resends from the earlier 37-turn campaign.

The selector at `2445aa6` separates the populations. The historical
test projects the old mixed observations into the resend bucket only
when reconstructing the archived decisions. No stored record changed.
The [new comparison](../../evals/native/endurance_replay_test.go) uses
the nine fixed observations to render turn one and checks its prompt
digest against the original. It then freezes the ten comparable
observations for the four follow-ups. Later adaptive costs never train
this comparison. The replay uses recorded output counts for window
accounting and writes expected files to simulate successful prior turns.

| Provider profile | Five archived prompts | Five replayed prompts | Reduction | Formats in replay |
|---|---:|---:|---:|---|
| Claude Code | 34,560 | 16,491 | 52.28% | TOON for all five |
| Codex | 34,650 | 16,806 | 51.50% | TOON then four JSON |

Counts use the compiler's reference tokenizer. All four follow-ups
included the eight required regions and reused the remaining 72.
These are offline prompt counts. No new model outcome, invoiced saving
or provider token reduction was measured.

The replay command above exercises both the historical reconstruction
and the revised selector. The staged race test passed at `28d8e39`.
The [SQLite regression](../../internal/cli/economy_resume_test.go)
also ran two missions through a scripted adapter with separate launches,
resumes and file checks. The original projection filtered the samples
correctly but displayed `full` for two verified resumes. At `249c2d2`
the estimate reports `resend`. Unverified first turns still cannot
qualify a format. The JSONL preview regression also passed.
