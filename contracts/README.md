# Contracts

Task output contracts and verification criteria: obligations a task must satisfy before a transition is allowed (FR03, FR09). Prefer JSON Schema plus a small Go validator over a free-form contract language.

For external capabilities (FR33–FR42), define versioned delegation and direct invocation contracts when consumed: operation identity, parent assignment, provider binding, mode, environment/session, typed input, scope, limits, expected artifacts and observations. Distinguish response, verified result, cancellation request, confirmed termination and unknown outcome. Do not use a model response as a substitute for verification. Direct invocation must not silently become delegation.

Global versioned contracts live in [schemas](../schemas/). The [optional
process provider](../docs/CLI.md#optional-process-provider) has two bounded
v1 operations. General remote invocation schemas and task-level contract
files are still open.
