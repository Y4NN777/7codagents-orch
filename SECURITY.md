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
  `bwrap` filesystem-write confinement was validated in the Docker dev
  container (`.devcontainer/`); on this host `bwrap` still fails to map uids
  and paths fail closed. The dev container grants `CAP_SYS_ADMIN` and
  disables the default AppArmor/seccomp profiles so nested `bwrap` can create
  namespaces; treat it as a development environment, not a hardened security
  boundary, do not run untrusted code in it and do not bake credentials or
  agent CLIs into its image. The boundary itself leaves the host root
  readable, does not isolate the network and is not a general sandbox or
  confidentiality boundary.
- Claude Code and Codex adapters exist behind the explicit non-default
  `mission run --native-opt-in` gate and local probes only. No successful live
  native call has been verified. Owner-authorized live smoke attempts failed
  on an expired Claude login, a Codex read-only `CODEX_HOME` failure and a
  Codex account usage limit. Each Codex run now copies a configured state
  source (`ORCH_CODEX_HOME` or an existing `~/.codex`) into a fresh mode-0700
  disposable directory outside the workspace, binds it writable as `HOME` and
  `CODEX_HOME` for that run, and removes it after success, failure or start
  failure. Symlinks and special files are skipped, copies are size-bounded,
  the source is not modified and credentials are not persisted in the
  workspace. The copy still exists in the temporary state directory during
  the run, and because the boundary leaves the host root readable it is not a
  confidentiality boundary. State is not retained across runs, so native
  Codex resume that depends on local state remains unverified.
- Policy enforcement, approvals and independent verification are not
  implemented (P0.5). Missing enforcement must block, not degrade silently.
- The CLI accepts no untrusted shell fragments and does not `eval` text, but it
  is not hardened against a malicious local repository. The opt-in live smoke
  can contact providers and incur cost only with explicit opt-in variables;
  its free `--check` preflight, local isolation verification script and
  `scripts/check.sh` make no provider call. Proxy variables present in the
  environment must be explicitly allowlisted for the live child or the
  harness refuses before launching. Live logs keep only allowlisted key names
  and numeric usage counters, never values or raw provider output.
- Secrets must stay out of the repository, fixtures, logs, tests and AI prompts.
  Do not place credentials in the workspace; copied Codex state is disposable
  and removed, and temporary homes used for live attempts must be cleaned up.

## Supported versions

None. Only the tip of `main` is developed; older revisions are not patched.
