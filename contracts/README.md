# Contracts

Task output contracts and verification criteria: the obligations a task must
satisfy before a transition is allowed (FR03, FR09). Prefer JSON Schema plus a
small Go validator over a free-form contract language.

**Status:** reserved. Global data contracts live in `schemas/` today; this
directory will hold task-level contracts once a workflow references one.

Not here: mission, event or receipt envelopes (`schemas/`).
