# Agents

Role and agent descriptors belong here when a slice needs them: responsibilities,
required capabilities, allowed scopes and expected outputs. Roles are composable;
a named agent is not a mandatory organization (PRD principle 5).

**Status:** reserved. No runtime agent code and no role descriptor exists yet.
Do not add an agent just to fill the directory; the first managed mission (P0.4)
decides the descriptor schema.

Not here: host launch/resume logic (`internal/host`), policy (root `policies/`),
task workflows (root `workflows/`).
