# P1–P7 · Native handoff and context fidelity

On 2026-12-29 four end-to-end chains passed with real Claude Code and
Codex launches. Two additional Codex controls passed. Keep JSON as the
machine contract. A restricted TOON table is useful for this repetitive
input, with insufficient evidence to change the default rendering.

## Design and limits

The [architecture](../ARCHITECTURE.md) allows optional TOON for model
context. The [SRS comparison](../02-SRS.md#evaluation-scenarios) requires
matched tasks, revisions, tools and limits. The [context design](../SYSTEM_DESIGN.md#context-processing)
also requires provenance, freshness and mandatory constraints. This fixture
tests one selected table. Policy and independent check contracts remain
enforced by the controller. No general context compression, production
renderer, arbitrary note interpolation or per-model routing was introduced.

- P1 and P4 install an old selection template in a disposable profile.
  A candidate must improve a matched reference case before scripted
  promotion. Load only the reviewed resource and apply its instruction
  to one row. This demonstrates controller use. Native auto-discovery
  and the skill's marginal benefit are separate questions.
- P2 prepares the instruction and twelve rules through two isolated tasks
  and a third fan-in with exact hashes. P3 records the bundle as a project
  note, retrieves it through mission context and checks the full body
  before rendering. A mismatch blocks the launch.
- Claude Code repairs uppercase greetings and selects R05 to add a prefix.
  Codex receives only the approved script in a clean fixture with updated
  tests. It preserves the prefix and adds the R10 suffix. The other rows
  are distractors. Independent acceptance must fail before each edit.
  Preserve normal names, unknown-option behavior and file scope. Verify
  default, named and mixed-case multiword shout output.
- Before each scripted receipt approval, P5–P7 schedule and claim a
  single-use workflow. The pinned local process provider computes the
  script digest directly. An assertion checks it against the controller's
  digest. Only the approved first-stage bytes are published to a private
  handoff path. Stage two requires that exact parent digest.
- These are two managed mission records per chain connected by the
  evaluation harness. The edits are sequential. This does not establish a
  shared agent session, general patch merge, browser use in the live task,
  remote provider negotiation or a durable distributed scheduler.

## Measurements

Live runner 5d3e156 on Linux amd64 with Go 1.26.12 and Bubblewrap.
Fresh sign-in copies per call, alternate Claude launcher, Haiku 4.5 with
Read and Edit and a USD 0.75 per-call cap. Codex requested GPT-5.6 Luna
with low reasoning. Model names describe configuration. The adapters
used a 90-second launch limit. The approved target was USD 5 per provider.
No hard dollar cap was available for Codex.

The [original records](../../evals/results/chain.jsonl) alternate JSON,
TOON, TOON, JSON. Each run uses the same canonical rule table and skill.
Claude started at e605d72 every time. Its edits produced two valid source
variants, so the initial Codex comparison (USD 0.00334110 vs 0.00328946)
was unbalanced. The [post hoc controls](../../evals/results/chain-controls.jsonl)
reuse the second and fourth handoffs in their opposite formats. The
matched Codex pairs use original chains 1 and 3, chain 2 and control 1,
and chain 4 and control 2. The audit checks both revision and parent.
All observations are retained. Controls were added after observing drift.

| Provider | Format | Passed | Input incl. cache | Output | Total seconds | Total USD |
| --- | --- | ---: | ---: | ---: | ---: | ---: |
| Claude Code | JSON | 2/2 | 59891 | 1812 | 26.947 | 0.05528850 |
| Claude Code | TOON | 2/2 | 59756 | 2125 | 26.846 | 0.05722000 |
| Codex | JSON | 3/3 | 103841 | 912 | 40.881 | 0.00498922 |
| Codex | TOON | 3/3 | 103457 | 848 | 42.923 | 0.00492868 |

Claude reported USD 0.11250850 total, with TOON 3.49% higher.
Codex totals USD 0.00991790 estimated, with TOON 1.21% lower. Use
[standard Luna pricing](https://developers.openai.com/api/docs/models/gpt-5.6-luna)
of USD 0.20, 0.02 and 1.20 per million uncached input, cached input and
output tokens. Subtract cached tokens once. CLI accounting covers whole
turns, including tool and cache effects. Claude input includes cache reads
and creation. Timings include managed execution and approval, excluding
profile staging and preflight. These values do not establish subscription
charges, typical savings or statistical significance.

| Payload | Compact JSON | TOON |
| --- | ---: | ---: |
| Table bytes | 799 | 326 |
| Table reference tokens | 231 | 148 |
| Claude prompt reference tokens | 305 | 222 |
| Codex prompt reference tokens | 308 | 225 |

The reference count uses tiktoken 0.14.0 with o200k_base on the decoded
strings emitted by --example-contexts. This is a common offline proxy.
The native clients did not report isolated prompt tokenizer counts.
The table saves 35.93% by this measure. Whole-turn input fell only 0.23%
and 0.37% respectively. A separate isolated check with @toon-format/toon
4.4.0 decoded the table and compared all twelve records with compact JSON.
The [TOON specification](https://github.com/toon-format/spec/blob/main/SPEC.md)
supports tabular arrays. The fixture rejects non-alphanumeric and
ambiguous scalar cells. No third-party runtime dependency was added.

## Offline replay

```bash
go run ./evals/native --audit-chain < evals/results/chain.jsonl
cat evals/results/chain.jsonl evals/results/chain-controls.jsonl |
  go run ./evals/native --audit-matched
go run ./evals/native --example-contexts
ORCH_VERIFY_ISOLATION=1 go test -race -count=1 ./evals/native
```

Example digests are reconstructed from fixture sources. The original
records contain the canonical table digest and byte counts, without a
captured full rendered prompt digest. The audit checks internal consistency
and cannot independently attest the original host or recover raw logs.

For new authorized runs, use the [native controls](P0.6-native.md)
and a private absolute ORCH_HANDOFF outside the fresh ORCH_EVAL_ROOT.
Run --live claude-code json then --live codex json, substituting toon
for the other arm. Set ORCH_PARENT_DIGEST for Codex to the approved
Claude Digest. Keep the original launch opt-in, disposable profiles,
budget controls and isolation. The harness does not impose the external
launcher cap. Retain incomplete records separately and investigate before
retrying. A missing or failed stage invalidates this complete-series audit.

Subsequent runs record the selected note ID, note revision, source mission
revision, note digest and exact rendered prompt digest before launch. This
addition was tested offline. The ten original records remain unchanged.
