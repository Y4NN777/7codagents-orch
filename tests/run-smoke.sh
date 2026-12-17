#!/usr/bin/env bash
# Independent P0.3 acceptance: disposable workspace, supervised run, timeout,
# SIGINT cancellation, attempts and worker-loss reconciliation through the CLI.
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
bin=${ORCH_BIN:-$root/var/bin/orch}
if [[ ! -x $bin ]]; then
  printf 'run smoke: missing %s (run scripts/check.sh or go build)\n' "$bin" >&2
  exit 1
fi
fixture=$root/tests/fixtures/feature-repo
work=$(mktemp -d "${TMPDIR:-/tmp}/orch-run.XXXXXX")
db=$work/state.db
extra_pids=()
cleanup() {
  local pid
  for pid in "${extra_pids[@]:-}"; do
    [[ -n $pid ]] && kill -KILL "$pid" 2>/dev/null || true
  done
  rm -rf -- "$work"
}
trap cleanup EXIT

fail() { printf 'run smoke: FAIL: %s\n' "$*" >&2; exit 1; }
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
    printf 'run smoke: command failed: orch %s\nexit=%d want=%d\n%s\n' "$*" "$status" "$want" "$OUT" >&2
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
first_number() { # first_number FIELD JSON
  printf '%s' "$2" | grep -oE "\"$1\": [0-9]+" | head -1 | grep -oE '[0-9]+' || true
}
wait_gone() { # wait_gone PID
  local deadline=$(( $(date +%s) + 10 ))
  while (( $(date +%s) < deadline )); do
    if ! kill -0 "$1" 2>/dev/null; then return 0; fi
    sleep 0.05
  done
  return 1
}
ready() { # ready ID
  expect 0 mission create --id "$1" --goal "run smoke" --criterion "C-1:fixture acceptance"
  expect 0 mission transition --id "$1" --to Ready --expect 1
}

# 1. Clean exit: workspace, Git baseline, captured stream, Verifying, exit 0.
ready M-OK
ws_ok=$work/ws-ok
expect 0 mission run --id M-OK --source "$fixture" --workspace "$ws_ok" -- \
  sh -c 'printf "hello, Ada\n" > greeting.txt && ./tests/acceptance.sh'
has "$OUT" '"ok": true' '"outcome": "exited"' '"state": "Verifying"' '"revision": 4' \
  '"run_id": "M-OK-run-1"' '"attempt": 1' '"type": "run.terminated"'
[[ -f $ws_ok/greeting.txt && -d $ws_ok/.git ]] || fail "workspace output or Git baseline missing"
[[ -f $ws_ok/.orch-workspace ]] || fail "workspace marker missing"
has "$(cat "$ws_ok/.orch/stdout.log")" 'acceptance ok: default greeting'
expect 0 mission events --id M-OK
has "$OUT" '"type": "run.started"' '"type": "run.terminated"' '"type": "mission.transitioned"' \
  '"run_id": "M-OK-run-1"' '"attempt": 1'
expect 0 mission attempts --id M-OK
has "$OUT" '"attempt": 1' '"run_id": "M-OK-run-1"' '"outcome": "exited"' '"exit_code": 0' '"pid_start"'
expect 0 mission show --id M-OK
has "$OUT" '"state": "Verifying"' '"revision": 4'

# 2. Non-zero exit: Failed with the observed exit code, exit 1, workspace kept.
ready M-FAIL
ws_fail=$work/ws-fail
expect 1 mission run --id M-FAIL --source "$fixture" --workspace "$ws_fail" -- \
  sh -c 'echo boom >&2; exit 7'
has "$OUT" '"outcome": "failed"' '"state": "Failed"' '"exit_code": 7' \
  '"reason": "worker exited with code 7"' '"kind": "worker_failed"'
has "$(cat "$ws_fail/.orch/stderr.log")" 'boom'
[[ -d $ws_fail/.git ]] || fail "failed workspace not kept"

# 3. Timeout: process group killed, timed_out recorded, exit 1.
ready M-TIMEOUT
ws_timeout=$work/ws-timeout
start=$SECONDS
expect 1 mission run --id M-TIMEOUT --source "$fixture" --workspace "$ws_timeout" \
  --timeout 200ms -- sh -c 'sleep 30'
has "$OUT" '"outcome": "timed_out"' '"state": "Failed"' \
  '"reason": "worker timed out after 200ms"' '"kind": "worker_timed_out"'
(( SECONDS - start < 5 )) || fail "timeout run took $((SECONDS - start))s"
[[ -d $ws_timeout/.git ]] || fail "timed-out workspace not kept"

# 4. SIGINT cancels the whole process group, mission Cancelled, exit 3.
ready M-CANCEL
ws_cancel=$work/ws-cancel
"$bin" --json --db "$db" mission run --id M-CANCEL --source "$fixture" --workspace "$ws_cancel" -- \
  sh -c 'sleep 30 & echo $! > child.pid; wait' >"$work/cancel.out" 2>&1 &
cancel_pid=$!
deadline=$(( $(date +%s) + 10 ))
worker_pid=
while (( $(date +%s) < deadline )); do
  worker_pid=$(first_number pid "$("$bin" --json --db "$db" mission attempts --id M-CANCEL 2>/dev/null || true)")
  if [[ -n $worker_pid && $worker_pid != 0 && -s $ws_cancel/child.pid ]]; then break; fi
  sleep 0.05
done
[[ -n $worker_pid && $worker_pid != 0 ]] || fail "cancelled attempt never recorded its pid"
child_pid=$(cat "$ws_cancel/child.pid")
[[ -n $child_pid ]] || fail "worker never started a grandchild"
extra_pids+=("$worker_pid" "$child_pid")
kill -TERM "$cancel_pid"
set +e
wait "$cancel_pid"
status=$?
set -e
(( status == 3 )) || fail "cancelled run exit $status want 3: $(cat "$work/cancel.out")"
OUT=$(cat "$work/cancel.out")
has "$OUT" '"outcome": "cancelled"' '"state": "Cancelled"' '"kind": "worker_cancelled"'
wait_gone "$worker_pid" || fail "worker still alive after cancellation"
wait_gone "$child_pid" || fail "grandchild still alive after cancellation"
extra_pids=()
[[ -d $ws_cancel/.git ]] || fail "cancelled workspace not kept"

# 5. Worker disappears: reconcile refuses while alive, marks lost once dead, exit 5.
ready M-CRASH
ws_crash=$work/ws-crash
"$bin" --json --db "$db" mission run --id M-CRASH --source "$fixture" --workspace "$ws_crash" -- \
  sleep 30 >"$work/crash.out" 2>&1 &
crash_pid=$!
deadline=$(( $(date +%s) + 10 ))
worker_pid=
while (( $(date +%s) < deadline )); do
  worker_pid=$(first_number pid "$("$bin" --json --db "$db" mission attempts --id M-CRASH 2>/dev/null || true)")
  if [[ -n $worker_pid && $worker_pid != 0 ]]; then break; fi
  sleep 0.05
done
[[ -n $worker_pid && $worker_pid != 0 ]] || fail "crash attempt never recorded its pid"
extra_pids+=("$worker_pid")
kill -KILL "$crash_pid"
set +e
wait "$crash_pid" 2>/dev/null
set -e
kill -0 "$worker_pid" 2>/dev/null || fail "worker left with the crashed supervisor"

expect 3 mission reconcile --id M-CRASH --attempt 1
has "$OUT" '"kind": "attempt_alive"'
expect 0 mission show --id M-CRASH
has "$OUT" '"state": "Running"' '"revision": 3'
expect 0 mission attempts --active
has "$OUT" '"mission_id": "M-CRASH"'

kill -KILL "$worker_pid"
wait_gone "$worker_pid" || fail "worker still alive after kill"
extra_pids=()
expect 5 mission reconcile --id M-CRASH --attempt 1
has "$OUT" '"outcome": "lost"' '"state": "Interrupted"' '"revision": 4' \
  '"type": "run.reconciled"' '"run_id": "M-CRASH-run-1"' '"attempt": 1' \
  '"kind": "attempt_lost"'
expect 0 mission attempts --id M-CRASH
has "$OUT" '"outcome": "lost"' '"ended_at"'
expect 0 mission attempts --active
has "$OUT" '"attempts": []'
expect 1 mission reconcile --id M-CRASH --attempt 1
has "$OUT" '"kind": "attempt_not_active"'

# 6. Usage error stays exit 2 and writes nothing.
expect 2 mission run --id M-OK --source "$fixture" -- sh -c true
has "$OUT" '"kind": "usage"'

printf 'run smoke: PASSED\n'
