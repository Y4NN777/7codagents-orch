# Security

This project is a pre-release bootstrap. There is no supported production
version and no security guarantee yet.

## Reporting

Report vulnerabilities privately through GitHub Security Advisories ("Report a
vulnerability" on the repository Security tab), not in a public issue. Include
the revision, the observed behaviour and a minimal reproduction. Do not include
real credentials or private data.

## Current boundaries (honest status)

- Default workspaces and fake-host runs are disposable Git copies for file
  coordination, not sandboxes. Optional `mission run --host local --isolate`
  and the gated native adapters use a probed bubblewrap-style boundary. Real
  `bwrap` filesystem-write confinement was validated only in a disposable VM;
  on this host `bwrap` fails to map uids and paths fail closed. The boundary
  leaves the host root readable, does not isolate the network and is not a
  general sandbox or confidentiality boundary.
- Claude Code and Codex adapters exist behind the explicit non-default
  `mission run --native-opt-in` gate and local probes only. No successful live
  native call has been verified. Owner-authorized live smoke attempts failed
  on an expired Claude login, a Codex read-only `CODEX_HOME` failure and a
  Codex account usage limit. Codex currently requires a writable `CODEX_HOME`
  that the boundary does not provide.
- Policy enforcement, approvals and independent verification are not
  implemented (P0.5). Missing enforcement must block, not degrade silently.
- The CLI accepts no untrusted shell fragments and does not `eval` text, but it
  is not hardened against a malicious local repository. The opt-in live smoke
  can contact providers and incur cost only with explicit opt-in variables.
- Secrets must stay out of the repository, fixtures, logs, tests and AI prompts.

## Supported versions

None. Only the tip of `main` is developed; older revisions are not patched.
