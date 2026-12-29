## Managed mission, context, delivery and provider integration

```yaml
date: "2026-12-29"
contributor: "Y4NN777"
tool_or_model: "OpenAI Codex"
purpose: "Integrate the six managed mission workstreams, exercise failure paths and document evidence."
files_or_sections_affected:
  - "internal/{cli,contextpack,continuity,execution,host,store}"
  - "internal/{integration,delivery,knowledge,mediation,skill,provider,workflow}"
  - "cmd/orch-mcp and providers/agentzero"
  - "evals/native, ontology/context.ttl, tests and scripts/check.sh"
  - "README, workflows and engineering documentation"
third_party_sources_consulted:
  - "Installed Claude Code and Codex command help, Codex app server schema and offline client behavior."
  - "Go MCP SDK v1.7.0 as a module dependency. The optional adapter uses the sibling 7orchbridge SDK."
  - "Dedicated Agent Zero runtime and local Debian image, both external to the repository."
license_review: "The MCP SDK LICENSE describes Apache-2.0 and remaining MIT contributions. No external binaries, images or SDK source vendored. Redistribution and transitive licence review remain open."
tests_or_evidence:
  - "Staged archive builds and targeted Go race tests for controller, SQLite, context, skills, Git and delivery."
  - "TestCompiledResumeSummary first rejected the new flag, then passed with the reviewed prompt and revoked-input checks."
  - "Claude Code and Codex registered the relay in temporary profiles. Discovery left the full grant available."
  - "TestDistributedPeers passed on two Docker Compose services after distinguishing refusal from unconfirmed delivery."
  - "See docs/verification/managed-integration.md for versioned evidence and exceptions."
open_risks:
  - "Managed trials reached two Claude Code turns and one Codex turn. Final session checks, model-backed Agent Zero delegation and a complete mixed mission remain open."
  - "Separate physical fault domains, provider accounting and power failure are outside the local tests."
  - "Review dependency notices and external runtime terms before distribution."
```
