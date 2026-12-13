#!/usr/bin/env bash
# Unrelated regression checks: the interface must stay honest about bad usage.
set -euo pipefail

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
greet="$here/../greet.sh"

tmp=$(mktemp -d "${TMPDIR:-/tmp}/orch-fixture.XXXXXX")
trap 'rm -rf -- "$tmp"' EXIT

set +e
"$greet" --bogus >"$tmp/out" 2>"$tmp/err"
status=$?
set -e

if (( status != 2 )); then
  printf 'regression FAIL: unknown flag exit = %d, want 2\n' "$status" >&2
  exit 1
fi
if [[ -s $tmp/out ]]; then
  printf 'regression FAIL: unknown flag wrote stdout: %s\n' "$(cat "$tmp/out")" >&2
  exit 1
fi
if ! grep -q '^usage:' "$tmp/err"; then
  printf 'regression FAIL: usage message missing from stderr\n' >&2
  exit 1
fi
printf 'regression ok: unknown flag rejected\n'
printf 'regression: PASSED\n'
