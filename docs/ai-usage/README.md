# AI-use records, one file per record

Add a record here as a new file, never by editing [`AI_USAGE.md`](../../AI_USAGE.md)
or an existing record. Two pull requests then never touch the same lines.

**File name:** `YYYY-MM-DD-short-slug.md`, lower case, digits and dashes only
(for example `2026-12-13-p0.1-bootstrap.md`). Files with another name
(this README, notes, drafts) are not records.

**Content:** a `## Title` heading, then the YAML block defined in
[`AI_USAGE.md`](../../AI_USAGE.md) ("Required fields"), with at least `date` and
`contributor` (GitHub login when available).

**Closing:** the owner closes a record, never its own contributor. A later
correction is a new dated record or a dated note; do not rewrite history.

The index at the end of `AI_USAGE.md` is generated from these files:

```bash
scripts/ai-usage.sh          # regenerate the index in AI_USAGE.md
scripts/ai-usage.sh --check  # fail when the index is stale
```

`scripts/check.sh` runs the check mode.
