# Five-turn native session experiment

On 2026-12-29 Claude Code and Codex each completed five turns with full
context and five with the active subset. Including every stopped attempt,
32 of 37 turns passed file verification across eleven sessions. Each
successful series used one launch and four native resumes. No host replies
or raw session IDs are published.

## Workload and controls

The [fixture](../../evals/native/session_fixture.go) supplied 80 regional
records, two operator profile files, one matching skill out of two and a
static Go dependency graph. Each host edited route, quota and fallback
configuration, then updated route and quota after catalog corrections.
Each file had eight exact lines. The verifier checked the target and
compared the workspace artifact digest against an independent expected
tree after every edit. The same session ID had to be observed throughout.
Unlike the [earlier release](adaptive-context.md), each series used
the native host port directly. Policy, receipt and CLI preview checks
remain separate local tests. The sessions lasted roughly one minute each.
These are long-input multi-turn tests. Multi-hour stability remains untested.

| Mode | First turn | Subsequent catalog rows | Five-turn prompt tokens | Reduction |
|---|---:|---|---:|---:|
| Full | 80 | 80 each | 52185 | baseline |
| Focused | 80 | 8 active each | 16305 | 68.76% |
| Delta (Claude) | 80 | 0, 0, 1, 1 | 12439 | 76.16% |
| Ranked delta (Codex) | 80, active first | 0, 0, 1, 1 | 12437 | 76.17% |

The goal, constraints, acceptance criteria and selected local inputs stay
in each message. The focused controller pins the eight known active IDs.
The compiler never guesses which rows are safe to omit. Delta relies on
the host retaining earlier context. A checkpoint is confirmed only after
successful verification. Both modes use the same native resume mechanism.

The experiment allocated 128000 tokens, reserved 8192 and updated used
capacity by adding each compiled prompt count and host-reported output
counter. This is a local allocation heuristic. Host summaries, hidden
instructions and tool traffic can change the actual window occupancy.
The byte cap was 65536. Independent Python tiktoken 0.14.0 o200k_base
counts and SHA-256 hashes agreed with the Go implementation on all
18 distinct messages in the 37 observations.

## Outcomes and costs

| Provider and mode | Verified turns | Elapsed seconds | Sum of USD readings |
|---|---:|---:|---:|
| Claude Code full | 5/5 | 53.819 | 0.68277850 |
| Claude Code delta | 5/5 | 52.252 | 0.43177970 |
| Claude Code focused | 5/5 | 59.088 | 0.46645280 |
| Codex focused | 5/5 | 70.293 | 0.05330094 |
| Codex full | 5/5 | 78.885 | 0.08103516 |
| Codex pilot delta | 1/2 | 37.092 | 0.01457942 |
| Codex pilot full | 1/2 | 36.248 | 0.01602438 |
| Codex delta attempt 1 | 0/1 | 22.707 | 0.00517068 |
| Codex delta attempt 2 | 0/1 | 22.952 | 0.00617310 |
| Codex delta diagnostic | 0/1 | 17.202 | 0.00483180 |
| Codex ranked delta | 5/5 | 77.499 | 0.04715724 |

Linux amd64, Go 1.26.12, isolated disposable configurations. Initial
runner dba7220 for Claude full and delta and both Codex pilots. Both
pilots failed target verification on the second turn. The rolling
adapter omitted the launch sandbox selection on resume. After restoring
workspace-write for rolling resumes, both full and focused passed
(8bca3cc). Claude focused ran on a973cf8. The two additional Codex
delta controls (b45dff9) failed the initial edit before compression.
That initial message has the same hash as the successful first turns.
A diagnostic run (74a760a) found an eight-line file with a final
newline and all eight lines wrong. The original target verification
remained unchanged.

The ranked run (ca2b910) set the eight active IDs as required only for
the initial message. This moved those rows to the front without dropping
any of the other 72 rows or increasing the first prompt token count.
It then sent only changes. All five edits passed in one Codex session.
Compared with standard delta, changing the parent digest also slightly
changes subsequent token counts. This successful run demonstrates
feasibility. The differing initial order and limited sample preclude
a claim that ranking alone caused the improvement. No changes from
these fixtures were deployed.

The authorized target was USD 10 each. Claude Code via aclaude used
claude-haiku-4-5-20251001 with Read and Edit. The wrapper capped full
and delta at USD 0.75 per invocation and focused at USD 0.45.
The sum of reported costs is USD 1.58101100. Codex used gpt-5.6-luna
at low effort. The sum of standard-rate estimates is USD 0.22827272
using [model pricing](https://developers.openai.com/api/docs/models/gpt-5.6-luna)
of USD 0.20, 0.02 and 1.20 per million uncached input, cached input and
output tokens respectively. Codex had a post-turn stop threshold of
USD 0.75. Aggregate usage may span multiple calls. Resume counters and
costs can include earlier turns, so sums can double-count prior work.
These figures are indicative only. No invoice or causal cost saving
can be inferred from this sample.

## Offline verification

```bash
go run ./evals/native --audit-sessions < evals/results/sessions.jsonl
go test -race ./internal/contextpack ./evals/native -run 'Test(Session|Profiles|Skills|Graph|Tokens)'
```

The [audit](../../evals/native/session_audit.go) reconstructs the prompts,
verifies counters and output hashes and requires the recorded failures
to remain visible. The [records](../../evals/results/sessions.jsonl)
preserve session hashes and counters. Reconstruction cannot independently
attest provider billing or recover discarded workspaces. Live trials
require explicit authorization, an unused ORCH_EVAL_ROOT under a private
directory, isolated local sign-ins, model and budget controls, and
ORCH_EVAL_CONFIRM=YES with `--live-session PROVIDER full|focused|delta|ranked`.
See the [operator guide](../CLI.md#incremental-sessions) for integration.
