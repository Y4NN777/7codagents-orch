#!/usr/bin/env bash
# Explicit opt-in live host smoke harness. Refuses by default; never called by
# scripts/check.sh or CI. Requires owner authorization, a budget cap and a
# confirmed live run. See docs/verification/P0.4-live-smoke-template.md.
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "$root"

refuse() { printf 'live-smoke: REFUSED: %s\n' "$*" >&2; exit 2; }

[[ ${ORCH_LIVE_SMOKE:-} == 1 ]] || refuse "set ORCH_LIVE_SMOKE=1 after owner authorization"
[[ ${ORCH_LIVE_SMOKE_CONFIRM:-} == YES ]] || refuse "set ORCH_LIVE_SMOKE_CONFIRM=YES to confirm a paid live call"
adapter=${ORCH_LIVE_SMOKE_ADAPTER:-}
case $adapter in
  claude) pkg=claude ;;
  codex) pkg=codex ;;
  *) refuse "ORCH_LIVE_SMOKE_ADAPTER must be claude or codex" ;;
esac

budget=${ORCH_LIVE_SMOKE_BUDGET_USD:-}
[[ $budget =~ ^[0-9]+([.][0-9]{1,4})?$ ]] || refuse "ORCH_LIVE_SMOKE_BUDGET_USD must be a positive number with at most 4 decimals"
if ! awk -v b="$budget" 'BEGIN { exit !(b > 0 && b <= 10) }'; then
  refuse "ORCH_LIVE_SMOKE_BUDGET_USD must be in (0,10]"
fi

timeout_seconds=${ORCH_LIVE_SMOKE_TIMEOUT_SECONDS:-120}
[[ $timeout_seconds =~ ^[0-9]+$ ]] || refuse "ORCH_LIVE_SMOKE_TIMEOUT_SECONDS must be an integer in [10,600]"
if (( timeout_seconds < 10 || timeout_seconds > 600 )); then
  refuse "ORCH_LIVE_SMOKE_TIMEOUT_SECONDS must be an integer in [10,600]"
fi

command -v go >/dev/null 2>&1 || refuse "go is required"
if [[ -n ${ORCH_LIVE_SMOKE_ISOLATION:-} ]]; then
  isolation_desc=$ORCH_LIVE_SMOKE_ISOLATION
else
  isolation_desc="(default bubblewrap from PATH)"
fi
printf 'live-smoke: adapter=%s date_utc=%s host=%s go=%s budget_usd=%s timeout_seconds=%s isolation=%s env_keys=%s resume=%s\n' \
  "$adapter" "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$(uname -srm)" "$(go version)" "$budget" "$timeout_seconds" \
  "$isolation_desc" "${ORCH_LIVE_SMOKE_ENV_KEYS:-}" "${ORCH_LIVE_SMOKE_RESUME:-0}"
printf 'live-smoke: WARNING: this invokes the real %s CLI, may contact its provider and may spend money up to the authorized budget.\n' "$adapter" >&2
printf 'live-smoke: record environment, cost and observed behavior in a new verification record; never paste secrets or raw provider output.\n' >&2

exec go test -tags live -v -count=1 -timeout "$((timeout_seconds + 30))s" -run '^TestLiveSmoke$' "./internal/host/${pkg}"
