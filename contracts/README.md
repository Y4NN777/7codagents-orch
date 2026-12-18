# Contracts

Task output contracts and verification criteria: obligations a task must satisfy before a transition is allowed (FR03, FR09). Prefer JSON Schema plus a small Go validator over a free-form contract language.

For external capabilities (FR33–FR42), define versioned delegation and direct invocation contracts when consumed: operation identity, parent assignment, provider binding, mode, environment/session, typed input, scope, limits, expected artifacts and observations. Distinguish response, verified result, cancellation request, confirmed termination and unknown outcome. Do not use a model response as a substitute for verification. Direct invocation must not silently become delegation.

**Status:** reserved. Global data contracts live in `schemas/`; this directory will hold task-level contracts once a workflow references one. No external invocation schema is implemented at P0.2.

Not here: global mission, event, receipt or other wire envelopes (`schemas/`).
