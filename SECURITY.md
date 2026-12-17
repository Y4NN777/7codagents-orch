# Security

This project is a pre-release bootstrap. There is no supported production
version and no security guarantee yet.

## Reporting

Report vulnerabilities privately through GitHub Security Advisories ("Report a
vulnerability" on the repository Security tab), not in a public issue. Include
the revision, the observed behaviour and a minimal reproduction. Do not include
real credentials or private data.

## Current boundaries (honest status)

- No sandbox or OS isolation is implemented or claimed. Disposable Git copies
  coordinate files for one run; they are not a security boundary.
- No real Claude/Codex host adapter is connected. The fake host executes nothing.
- Policy enforcement, approvals and independent verification are not
  implemented (P0.5). Missing enforcement must block, not degrade silently.
- The CLI accepts no untrusted shell fragments and does not `eval` text, but it
  is not hardened against a malicious local repository.
- Secrets must stay out of the repository, fixtures, logs, tests and AI prompts.

## Supported versions

None. Only the tip of `main` is developed; older revisions are not patched.
