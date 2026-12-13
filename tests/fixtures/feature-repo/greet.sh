#!/usr/bin/env bash
# Fixture feature used by the P0 acceptance and regression checks. Deterministic,
# no network, no writes outside stdout/stderr.
set -euo pipefail

usage() {
  printf 'usage: %s [--shout] [name]\n' "${0##*/}" >&2
  exit 2
}

shout=0
if [[ ${1:-} == --shout ]]; then
  shout=1
  shift
fi
if [[ ${1:-} == --help || ${1:-} == -h ]]; then
  usage
fi
if [[ ${1:-} == -* ]]; then
  usage
fi

name=${1:-world}
message="hello, ${name}"
if (( shout )); then
  message=${message^^}
fi
printf '%s\n' "$message"
