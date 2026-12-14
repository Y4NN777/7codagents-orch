# Working on 7codagents-orch

Read and follow [`AGENTS.md`](AGENTS.md) first; it is the shared engineering
guidance for humans and coding agents. This file only adds tooling hooks.

- Product direction and requirements: [`docs/01-PRD.md`](docs/01-PRD.md),
  [`docs/02-SRS.md`](docs/02-SRS.md).
- Design and architecture: [`docs/SYSTEM_DESIGN.md`](docs/SYSTEM_DESIGN.md),
  [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md).
- Foundation decisions: [`docs/socle.md`](docs/socle.md).
- Current implementation slices: [`docs/P0.3-PLAN.md`](docs/P0.3-PLAN.md).
- AI provenance: [`AI_USAGE.md`](AI_USAGE.md).

Verify with the repository's own checks; do not invent a different command:

gstack:verify: ./scripts/check.sh

Run that command in the assignment's requested execution environment. Follow
`AGENTS.md` for toolchain preparation, resource bounds and evidence; this file
does not grant publication or provider authority.
