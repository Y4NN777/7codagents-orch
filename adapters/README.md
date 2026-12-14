# Adapters

External adapter assets that are not Go domain code: launch profiles, host configuration templates, protocol fixtures or wrapper scripts. Go implementations of the `internal/host` port stay in `internal/host/<name>`.

The v0.6 design distinguishes agent execution/delegation (A) from direct capability invocation (B). Agent Zero is the initial optional provider for both. Delegation uses an external agent session; direct capabilities use typed runtime operations without an auxiliary model for deterministic actions. Keep provider types out of domain code. Add a distinct capability port when its first consumer needs it. A separately packaged bridge is an external integration, not a Python dependency of the core.

**Status:** reserved. The deterministic fake host lives in `internal/host/fake`; no real Claude/Codex or Agent Zero adapter exists at P0.2. Probe and test both integration modes before declaring support.

Rule: no production credentials, no untrusted `eval`, quoted arguments, explicit provider version, scoped permissions, bounded calls, artifact provenance and conformance fixtures. Unknown external effects require reconciliation; a closed chat is not proof of process termination.
