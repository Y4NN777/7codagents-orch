# Contributing

This project is pre-release. Read [`AGENTS.md`](AGENTS.md) first; it governs
engineering work. The product direction is in [`docs/`](docs/).

## Before changing behavior

- Read the relevant documents: PRD (problem and boundaries), SRS (requirement
  IDs and acceptance indications), System Design (domain and invariants),
  Software Architecture (ports and increments).
- Inspect existing code and tests. Start with the current increment (B: managed
  feature mission) and the next technical step, not with speculative modules.
- Prefer the standard library and small pure-Bash scripts. Add a dependency only
  with a recorded justification.

## Change rules

- One reviewable deliverable per change. Name the requirement IDs and the
  acceptance checks it covers.
- Behaviour changes come with a check that fails without the change. Report
  failed, skipped and unrun checks explicitly.
- Do not scaffold empty packages or an unused abstraction. A directory in this
  repository may be reserved without containing code.
- Keep secrets and private data out of commits, prompts and fixtures.
- Update the affected specification when implementation reveals a consequential
  deviation. Surface document conflicts instead of silently choosing.
- Do not push, merge, publish, deploy or alter external resources without owner
  authority.

## Verification

```bash
./scripts/bootstrap.sh   # toolchain preflight and build
./scripts/check.sh       # format, vet, tests, build, doctor, shell, fixtures, AI index
```

For an increment, record the actual commands, revision, observed results,
failed or skipped checks and remaining limits under `docs/verification/`.
Do not claim success from a model assertion, an exit code or missing evidence.

## AI assistance

Material AI assistance is disclosed per [`AI_USAGE.md`](AI_USAGE.md). Use the
pull request template; for large or externally sourced changes add a dated
record under [`docs/ai-usage/`](docs/ai-usage/) and run `scripts/ai-usage.sh`.

## License

Project licensing is undecided (ADR-006). Do not copy upstream code without
reviewing its licence and notices first.
