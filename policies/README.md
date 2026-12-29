# Mission policies (P0.5)

Use `mission create --policy FILE` to snapshot a JSON profile into the goal.
The creating effective UID owns the grants. The file can be removed afterwards.
The controller reserves the `policy:` constraint namespace. Existing missions
without profiles keep their existing local and native gates.

```json
{
  "version": 1,
  "max_attempts": 2,
  "timeout_seconds": 60,
  "workspace_root": "/tmp/example",
  "require_isolation": true,
  "rules": [
    {"actor":"operator","action":"launch","resource":"local","effect":"approve"},
    {"actor":"operator","action":"verify","resource":"local","effect":"allow"},
    {"actor":"operator","action":"approve","resource":"local","effect":"allow"}
  ]
}
```

Use a private absolute workspace parent. A run needs a new descendant,
a positive timeout within the ceiling (at most one day) and, here, `--isolate`.
Resources match the canonical host name exactly. Deny wins over approval,
approval over allow. No match denies. Only launch accepts the approve effect.
Inspect the request and repeat with the returned `--authorize DIGEST`.
Changing the revision, attempt, host, assignment, prompt, command, input
content, source, workspace, isolation or timeout invalidates that decision.
The controller checks the copy again in the transaction that records
`run.started.policy_digest`. Verification and final approval have separate
grants. Final approval still needs the current READY receipt and revision.

## Enforcement boundary

- The local controller, operator, source, runtime configuration and database
  are trusted. A digest identifies consent to one request. It supplies no
  authentication against another process running as the same UID.
- Workspace placement alone cannot confine a command. Mandatory isolation
  requires the system bubblewrap path locally or the native adapter boundary.
  Both govern filesystem writes. Neither establishes network isolation.
  `no_network` rejects local and native launches. Either strict flag selects
  the isolated verifier. Unsupported controls and unknown fields fail closed.
- Native execution additionally requires `allow_unknown_cost: true` and
  `--native-opt-in`. Time and attempts are bounded. There is no monetary
  ceiling or metering for arbitrary commands. Use trusted local fixtures.
- Version 1 limits input profiles to 64 KiB. The artifact fingerprint limits
  apply to source and copy. Authorization does not cover external executables,
  environment changes, or files outside the source tree.
