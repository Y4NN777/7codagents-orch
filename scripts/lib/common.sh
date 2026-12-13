#!/usr/bin/env bash
# Shared Bash conventions for 7codagents-orch. Source this file; do not
# execute it. Scripts stay small, quote expansions and never eval untrusted text.
set -euo pipefail

die() {
  printf 'orch: %s\n' "$*" >&2
  exit 1
}

require_cmd() {
  command -v "$1" >/dev/null 2>&1 || die "required command not found: $1"
}

repo_root() {
  git rev-parse --show-toplevel 2>/dev/null || die "not inside a git repository"
}

# mktemp_dir creates a disposable directory owned by the current script.
mktemp_dir() {
  mktemp -d "${TMPDIR:-/tmp}/orch.XXXXXX"
}

cleanup_dir() {
  local dir=${1:-}
  [[ -n $dir && -d $dir ]] && rm -rf -- "$dir"
}
