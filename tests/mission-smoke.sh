#!/usr/bin/env bash
# Independent P0.2 acceptance: mission store, optimistic transitions, event
# journal and DAG validation through the CLI. Uses a disposable database.
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
bin=$root/var/bin/orch
work=$(mktemp -d "${TMPDIR:-/tmp}/orch-mission.XXXXXX")
db=$work/state.db
trap 'rm -rf -- "$work"' EXIT

fail() { printf 'mission smoke: FAIL: %s\n' "$*" >&2; exit 1; }
orch() { "$bin" --json --db "$db" "$@"; }
OUT=
expect() { # expect EXIT -- command...; sets OUT
  local want=$1; shift
  local status
  set +e
  OUT=$(orch "$@" 2>&1)
  status=$?
  set -e
  if (( status != want )); then
    printf 'mission smoke: command failed: orch %s\nexit=%d want=%d\n%s\n' "$*" "$status" "$want" "$OUT" >&2
    exit 1
  fi
}
has() { # has TEXT -- needle...
  local text=$1; shift
  local needle
  for needle in "$@"; do
    case $text in
      *"$needle"*) ;;
      *) fail "missing ${needle@Q} in output" ;;
    esac
  done
}

expect 0 mission create --id M-SMOKE --goal "smoke the mission store" \
  --criterion "C-1:store round trip" --constraint "no network"
has "$OUT" '"state": "Draft"' '"revision": 1' '"mission.created"'

expect 0 mission transition --id M-SMOKE --to Ready --expect 1
has "$OUT" '"state": "Ready"' '"revision": 2'

expect 0 mission transition --id M-SMOKE --to Running --expect 2
has "$OUT" '"state": "Running"' '"revision": 3'

# A reason is mandatory to fail a mission, and a rejected transition is a usage error.
expect 2 mission transition --id M-SMOKE --to Failed --expect 3
has "$OUT" '"kind": "reason_required"'

expect 0 mission transition --id M-SMOKE --to Failed --expect 3 --reason "fixture failure"
has "$OUT" '"state": "Failed"' '"revision": 4'

# Failed is terminal: the next edge is rejected without changing state.
expect 1 mission transition --id M-SMOKE --to Ready --expect 4
has "$OUT" '"kind": "invalid_transition"'

# A stale revision is inconsistent state, not a generic failure.
expect 5 mission transition --id M-SMOKE --to Cancelled --expect 1 --reason "stale"
has "$OUT" '"kind": "stale_revision"'

# The journal is contiguous and survives reopening the database.
expect 0 mission events --id M-SMOKE
has "$OUT" '"mission.created"' '"mission.transitioned"' '"sequence": 4'
expect 0 mission show --id M-SMOKE
has "$OUT" '"state": "Failed"' '"revision": 4'

# DAG validation: order is topological, an unknown prerequisite is rejected.
expect 0 mission create --id M-DAG --goal "graph" --criterion "C-1:ordered"
has "$OUT" '"mission.created"'
expect 0 mission task add --id M-DAG --task T-0 >/dev/null
expect 0 mission task add --id M-DAG --task T-1 --needs "T-0=greeting.txt" >/dev/null
expect 0 mission dag --id M-DAG
has "$OUT" '"valid": true' "$(printf '"order": [\n      "T-0",\n      "T-1"\n    ]')"
expect 1 mission task add --id M-DAG --task T-2 --needs T-404
has "$OUT" '"kind": "invalid_dag"'

# P0.5. Exercise the two prewritten checks in separate snapshots.
fixture=$root/tests/fixtures/feature-repo
pins=()
for name in acceptance regression; do
  digest=$(sha256sum "$fixture/tests/$name.sh")
  pins+=(--criterion "$name:$name passes" --constraint "check:$name:${digest%% *}:tests/$name.sh")
done
expect 0 mission create --id M-VERIFY --goal "verify greeting" "${pins[@]}"
expect 0 mission transition --id M-VERIFY --to Ready --expect 1
expect 0 mission run --id M-VERIFY --host fake --source "$fixture" --workspace "$work/fixture"
expect 3 mission transition --id M-VERIFY --to Succeeded --expect 4
expect 0 mission verify --id M-VERIFY --expect 4
has "$OUT" '"decision": "READY"' '"criterion_id": "acceptance"' '"criterion_id": "regression"'
receipt=$(sed -n 's/.*"receipt_id": "\([^"]*\)".*/\1/p' <<<"$OUT")
[[ -n $receipt ]] || fail "missing receipt"
printf 'exit 1\n' >"$work/fixture/greet.sh"
expect 3 mission approve --id M-VERIFY --expect 4 --receipt "$receipt"
expect 3 mission verify --id M-VERIFY --expect 4
has "$OUT" '"decision": "FAILED"'
cp "$fixture/greet.sh" "$work/fixture/greet.sh"
expect 3 mission approve --id M-VERIFY --expect 4 --receipt "$receipt"
expect 0 mission verify --id M-VERIFY --expect 4
receipt=$(sed -n 's/.*"receipt_id": "\([^"]*\)".*/\1/p' <<<"$OUT")
expect 0 mission approve --id M-VERIFY --expect 4 --receipt "$receipt"
has "$OUT" '"state": "Succeeded"' '"revision": 5'

printf 'mission smoke: PASSED\n'
