# Adapters

External adapter assets that are not Go domain code: launch profiles, host configuration templates, protocol fixtures or wrapper scripts. Go implementations of the `internal/host` port stay in `internal/host/<name>`.

The v0.6 design distinguishes agent execution/delegation (A) from direct capability invocation (B). Agent Zero is the initial optional provider for both. Delegation uses an external agent session; direct capabilities use typed runtime operations without an auxiliary model for deterministic actions. Keep provider types out of domain code. Add a distinct capability port when its first consumer needs it. A separately packaged bridge is an external integration, not a Python dependency of the core.

This directory is reserved for external assets. The [Claude Code](../internal/host/claude)
and [Codex](../internal/host/codex) adapters implement the Go host port.
The [local process provider](../docs/CLI.md#optional-process-provider)
is deterministic. Agent Zero conformance remains open.

Keep credentials out of adapter assets. Verify operation identity, scope and provenance before accepting a result. Reconcile uncertain effects before retry.
