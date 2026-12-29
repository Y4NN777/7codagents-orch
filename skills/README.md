# Portable skills

A package is a directory named after its SKILL.md frontmatter name. Names
use up to 64 lowercase letters, digits and separating hyphens. A description
is required. Keep the YAML header within 32 KiB and the Markdown in UTF-8.
Optional metadata includes version, category, tags, tools, platforms and env.
The last four are lists. Env lists required environment variable names. Only presence is checked. Platform values use Go operating system names.

The inspector hashes file paths, contents and executable flags. It accepts
regular resources up to 4 MiB each, 16 MiB in total and at most 512 entries.
It excludes empty directories from the manifest and rejects .git directories,
links and special files. Inspection never executes package code.

## Dependencies

Go's standard library lacks a YAML reader. The inspector uses
go.yaml.in/yaml/v3 v3.0.6 for quoted and multiline frontmatter and duplicate
field detection. Retain its MIT and Apache-2.0 licence texts and NOTICE in
redistributions. The existing golang.org/x/sys dependency is used directly
for Linux openat2 with beneath, no-symlink and no-mount-crossing resolution.
A kernel without that support refuses the read.

## Native discovery experiment

With both CLIs on PATH, an operator can run the following offline test.
It requires Linux, /usr/bin/bwrap, a working private network namespace and
a writable /var/tmp. It creates disposable homes and profiles. No provider
prompt is sent. Do not add real sign-in state to the test profiles.

```bash
go test -tags nativecheck -count=1 -v ./internal/skill -run TestOfflineDiscovery
```

On 2026-12-29, Linux amd64 with Go 1.26.12 and Bubblewrap 0.11.0,
Claude Code 2.1.358 listed the fixture in its initialization command list
under .claude/skills. Codex 0.177.4 included the fixture in local debug
prompt input under .agents/skills. Both listed it after install and enable,
omitted it after disable and remove, and omitted the instruction body during
discovery. These observations cover local discovery only. Native model use
and script execution were not exercised.
