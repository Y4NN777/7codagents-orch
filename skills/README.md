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
