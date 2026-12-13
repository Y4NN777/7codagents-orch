## 2026-12-13 — Foundation scaffold

```yaml
date: "2026-12-13"
contributor: "Y4NN777"
tool_or_model: "OpenCode with DeepSeek V4.1 Flash Free"
purpose: "Scaffold the foundation: document the reserved responsibility directories, add CI, repository hygiene, contribution and security policies; no behavior changed"
files_or_sections_affected:
  - "agents/ skills/ workflows/ policies/ contracts/ ontology/ hooks/ adapters/ profiles/ evals/ (README only)"
  - ".github/workflows/check.yml, .editorconfig, .gitattributes"
  - "CONTRIBUTING.md, SECURITY.md, README.md"
third_party_sources_consulted: []
license_review: "NOT APPLICABLE (no third-party code copied; project licence undecided, ADR-006)"
tests_or_evidence:
  - "./scripts/check.sh: PASSED after the scaffold (format, vet, tests, build, doctor, shells, fixtures, AI index)"
  - "workflow YAML parsed before commit; the CI run itself is only observed after push"
open_risks:
  - "reserved directories can rot if no slice consumes them; each README states its status and none contains code"
  - "CI uses action major tags (checkout@v4, setup-go@v5), not pinned commit SHAs"
  - "the first CI execution on GitHub is not yet observed; a local check is not a CI run"
```
