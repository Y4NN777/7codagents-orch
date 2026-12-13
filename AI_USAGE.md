# AI use and provenance

AI output is an untrusted proposal. The human owner remains responsible for
requirements, architecture, security, tests, licences and every claim of
success. Generating, translating or rewriting code with AI does not remove
third-party copyright or licence obligations.

Do not send secrets, credentials, private user data or confidential external
material to AI systems. Do not treat AI output as evidence that a command, test,
review, measurement or security check actually occurred; only observed results
count (AGENTS.md, work protocol 5).

This project follows the provenance practice used in 226os and Kio, with the
record kept next to the change while the contribution history is small.

## Disclosure level

Use the lightest level that keeps the record reviewable:

| Level | When | Where |
|---|---|---|
| 1 — default | Any material AI assistance on a change | Pull request description |
| 2 — per-record | Large, multi-contributor or externally sourced change | `docs/ai-usage/<date>-<slug>.md`, one file per record, plus a PR link |

Level 1 is a short block in the pull request. Level 2 copies the same fields
into a dated file so records can be reviewed without editing a shared log (the
practice 226os adopted after merge conflicts). Never rewrite an existing record
to make a later claim true; add a new record or a dated correction.

## Required fields

```yaml
date: "YYYY-MM-DD"
contributor: ""                     # GitHub login when available
tool_or_model: ""
purpose: ""
files_or_sections_affected: []
third_party_sources_consulted: []
license_review: ""                  # NOT APPLICABLE, a verified licence, or ACCEPTED_BY_OWNER (date)
tests_or_evidence: []               # commands and results actually observed
open_risks: []
```

Use `Not run` for a check that did not run, and keep failed or skipped checks
visible. Name the tool or model when known; "unknown" is honest when it is not.

## Pull request checklist

Add this to the PR description for material AI assistance:

```text
AI tool or model:
Purpose and affected files:
Third-party sources and licence checks:
Tests run and results:
Unverified behavior or open risks:
```

A human reviewer accepts the change through GitHub. Reviewing AI output is not
the same as verifying it, and an approval does not turn unverified claims into
evidence.

## Records

### 2026-12-13 — P0.1 bootstrap and repository publication

```yaml
date: "2026-12-13"
contributor: "Y4NN777"
tool_or_model: "OpenCode with DeepSeek V4.1 Flash Free"
purpose: "Turn the owner-supplied ETF 0.3 document package into the repository baseline: Go module and CLI, host port and deterministic fake host, JSON schemas, Bash conventions, fixture repository, verification record; align identity and retain history on publication"
files_or_sections_affected:
  - "AGENTS.md, README.md, go.mod, cmd/orch, internal/cli, internal/host, internal/host/fake"
  - "schemas/mission.schema.json, schemas/event.schema.json, schemas/verification-receipt.schema.json"
  - "scripts/bootstrap.sh, scripts/check.sh, scripts/lib/common.sh"
  - "tests/fixtures/feature-repo/**"
  - "docs/01-PRD.md (D01 identity), docs/verification/P0.1.md"
third_party_sources_consulted: []
license_review: "NOT APPLICABLE (no third-party code copied; project licence undecided, ADR-006)"
tests_or_evidence:
  - "./scripts/check.sh: PASSED (gofmt, go vet, go test, go build, doctor, bash -n x6, fixture acceptance and regression)"
  - "go test ./...: 18 tests pass"
  - "orch --json host simulate scenarios success/failure/crash/timeout: expected outcomes, invalid input exits 2"
  - "git history: 151 commits reachable from main at bootstrap publication (before this record's commit), all authored with the owner's linked email; tree unchanged by the identity rewrite"
open_risks:
  - "AI-written code has not had an independent human line-by-line review; P0.1 is a bootstrap, not a mission implementation"
  - "no real Claude/Codex adapter, no SQLite store, no supervisor, no sandbox; no end-to-end mission or matched baseline"
  - "documents in docs/ are the owner's ETF package; their claims remain proposals until implemented and verified"
```
