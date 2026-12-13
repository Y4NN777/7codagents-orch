## 2026-12-13 — Foundation decisions recorded (socle)

```yaml
date: "2026-12-13"
contributor: "Y4NN777"
tool_or_model: "OpenCode with DeepSeek V4.1 Flash Free"
purpose: "Close the foundation loop: publish the socle scope, its accepted/open decisions and their evidence; log the consequential decisions in the gstack decision log; give the repository one documented verification entry point for gstack"
files_or_sections_affected:
  - "docs/socle.md (new): socle scope, ADR-001..012 with status and rationale, evidence, next step"
  - "README.md: link to the foundation decisions"
  - "CLAUDE.md (new): agent tooling hook declaring gstack:verify: ./scripts/check.sh"
third_party_sources_consulted: []
license_review: "NOT APPLICABLE (no third-party code copied; project licence undecided, ADR-006)"
tests_or_evidence:
  - "./scripts/check.sh: PASSED after the change (gofmt, vet, tests, build, doctor, shell syntax, fixture acceptance and regression, AI index)"
  - "gstack-checks detect: CHECK verify ./scripts/check.sh, TESTS pregate selection, TRUST untrusted before trust"
  - "gstack-checks trust: trusted 1 check and the pregate test commands for the repository"
  - "gstack-checks quick: VERIFY PASS: verify, tests in 0.4s"
  - "gstack-decision-log: 8 decisions written, ids printed; gstack-decision-search returns them"
open_risks:
  - "The 'user' source on logged decisions reflects owner intent already stated in AGENTS.md and the conversation; the owner has not re-confirmed each wording line by line"
  - "ADR-001 (SQLite driver), ADR-004 (workflow schema) and ADR-006 (licensing) stay open and block their dependent slices"
  - "The gstack decision log lives in the local gstack state root, not in the repository, so it is not portable with the clone"
  - "gstack trusted the check command locally; a fresh clone needs the same trust step"
```
