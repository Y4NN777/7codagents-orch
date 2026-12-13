# Adapters

External adapter assets that are not Go domain code: launch profiles, host
configuration templates, protocol fixtures or wrapper scripts for tools the
core calls. Go implementations of the `internal/host` port stay in
`internal/host/<name>` and are compiled and tested there.

**Status:** reserved. The deterministic fake host lives in
`internal/host/fake`; no real Claude/Codex adapter exists yet (P0.4).

Rule: no production credentials, no untrusted `eval`, quoted arguments, and a
conformance fixture before claiming host support.
