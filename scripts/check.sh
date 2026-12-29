#!/usr/bin/env bash
# Independent verification for the current increment. Runs formatting, vet,
# tests, build, schema doctor, shell syntax, fixture checks and smoke scripts.
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "$root"

fail=0
note() { printf 'check: %s\n' "$*"; }
bad()  { printf 'check: FAIL: %s\n' "$*" >&2; fail=1; }

unformatted=$(gofmt -l .)
if [[ -n $unformatted ]]; then
  bad "gofmt required for:"$'\n'"$unformatted"
else
  note "gofmt clean"
fi

if go vet ./...; then note "go vet ok"; else bad "go vet"; fi
if go test -race ./... -count=1; then note "go test -race ok"; else bad "go test -race"; fi

mkdir -p var/bin
if go build -o var/bin/orch ./cmd/orch; then note "go build ok"; else bad "go build"; fi

if ./var/bin/orch doctor; then note "doctor ok"; else bad "doctor"; fi

if ./scripts/ai-usage.sh --check; then
  note "ai-usage index ok"
else
  bad "ai-usage index stale (run scripts/ai-usage.sh)"
fi

shopt -s nullglob
for script in scripts/*.sh scripts/lib/*.sh tests/*.sh \
  tests/fixtures/feature-repo/*.sh tests/fixtures/feature-repo/tests/*.sh; do
  if bash -n "$script"; then
    note "bash -n $script"
  else
    bad "bash -n $script"
  fi
done

if tests/mission-smoke.sh; then
  note "mission smoke ok"
else
  bad "mission smoke"
fi

if [[ ${ORCH_VERIFY_MCP:-0} == 1 ]]; then
  if (cd cmd/orch-mcp && go mod verify && go vet ./... &&
      go build -o ../../var/bin/orch-mcp . &&
      ORCH_MCP_BINARY="$root/var/bin/orch-mcp" go test -race -count=1 ./...); then
    note "MCP stdio and isolated relay ok"
  else
    bad "MCP server"
  fi
else
  note "MCP skipped (set ORCH_VERIFY_MCP=1)"
fi

if [[ ${ORCH_VERIFY_DELIVERY:-0} == 1 ]]; then
  if tests/delivery-smoke.sh; then note "delivery smoke ok"; else bad "delivery smoke"; fi
else
  note "delivery smoke skipped (set ORCH_VERIFY_DELIVERY=1)"
fi

if [[ ${ORCH_VERIFY_DISTRIBUTED:-0} == 1 ]]; then
  if CGO_ENABLED=0 go build -o var/bin/orch-distributed ./cmd/orch &&
      ORCH_DISTRIBUTED_BINARY="$root/var/bin/orch-distributed" go test -count=1 -run "^TestDistributedPeers$" ./internal/delivery; then
    note "distributed smoke ok"
  else
    bad "distributed smoke"
  fi
fi

if tests/run-smoke.sh; then
  note "run smoke ok"
else
  bad "run smoke"
fi

if tests/fixtures/feature-repo/tests/acceptance.sh; then
  note "fixture acceptance ok"
else
  bad "fixture acceptance"
fi
if tests/fixtures/feature-repo/tests/regression.sh; then
  note "fixture regression ok"
else
  bad "fixture regression"
fi

if (( fail )); then
  printf 'check: FAILED\n' >&2
  exit 1
fi
printf 'check: PASSED\n'
