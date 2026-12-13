#!/usr/bin/env bash
# Prewritten acceptance checks for the fixture feature. These are the checks a
# managed mission must satisfy; they do not assert orchestration behavior.
set -euo pipefail

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
greet="$here/../greet.sh"

expect() {
  local name=$1 want=$2
  shift 2
  local got
  got=$("$greet" "$@")
  if [[ $got != "$want" ]]; then
    printf 'acceptance FAIL: %s: got %q, want %q\n' "$name" "$got" "$want" >&2
    exit 1
  fi
  printf 'acceptance ok: %s\n' "$name"
}

expect "default greeting" "hello, world"
expect "named greeting" "hello, Ada" "Ada"
expect "shout greeting" "HELLO, ADA" --shout "Ada"
printf 'acceptance: PASSED\n'
