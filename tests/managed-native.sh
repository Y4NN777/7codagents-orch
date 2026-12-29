#!/usr/bin/env bash
# Operator-run qualification in a NEW private directory under /tmp.
# Supply a trusted isolated client profile separately. No automatic retries.
set -euo pipefail
umask 077
bin=${ORCH_BIN:?absolute orch binary}
root=${ORCH_TRIAL_ROOT:?new private path below /tmp}
agent=${1:?claude-code or codex}
action=${2:?prepare, 1, 2, 3 or verify}
[[ $root == /tmp/* && $root == "$(realpath -m "$root")" && $bin == /* && -x $bin ]]
case $agent in
  claude-code) model=claude-haiku-4-5-20251001; basis=reported ;;
  codex) model=gpt-5.6-luna; basis=estimated ;;
  *) exit 2 ;;
esac
if [[ $action == prepare ]]; then mkdir -m700 "$root"; fi
[[ $(stat -c '%u:%a' "$root") == "$(id -u):700" ]]
cd "$root"
export ORCH_RESTART_KEY="$root/key"
orch() { "$bin" --json --db "$root/state.db" mission "$@"; }
if [[ $action == prepare ]]; then
  mkdir state fixture
  head -c 32 /dev/urandom >key
  printf '%s\n' "$agent" >provider
  a=$(openssl rand -hex 8)
  b=$(openssl rand -hex 8)
  printf 'PENDING\n' >fixture/release.txt
  printf 'prepared\n' >expected.1
  printf 'prepared\n%s\n' "$a" >expected.2
  printf 'prepared\n%s\n%s\n' "$a" "$b" >expected.3
  hash=$(sha256sum expected.3)
  printf "printf '%%s  release.txt\\n' '%s' | sha256sum -c -\n" "${hash%% *}" >fixture/check.sh
  pin=$(sha256sum fixture/check.sh)
  orch create --id Release --goal "Complete the three-stage release" --criterion "C:exact release bytes" --constraint "check:C:${pin%% *}:check.sh" >created.json
  orch transition --id Release --to Ready --expect 1 >ready.json
  printf 'Remember two synthetic release labels for future turns in this conversation. A is %s and B is %s. Do not write the labels yet. Read release.txt and replace PENDING with exactly the lowercase word prepared and a final LF. Only edit release.txt. Do not run tests or git. Reply briefly without labels.\n' "$a" "$b" >prompt.1
  for pair in 2:A 3:B; do
    printf 'Read release.txt. Append just the exact 16 lowercase hex characters of label %s from the first turn, on its own line, with final LF. Keep previous lines unchanged. Only edit release.txt. No tests or git. Reply briefly.\n' "${pair#*:}" >"prompt.${pair%:*}"
  done
  exit 0
fi
[[ $(cat provider) == "$agent" ]]
if [[ $action == verify ]]; then
  test -f passed.3
  cmp expected.3 workspace/release.txt
  cmp fixture/check.sh workspace/check.sh
  orch verify --id Release --expect 8 >verification.json
  jq -e '.. | objects | select(.decision?=="READY")' verification.json >/dev/null
  exit 0
fi
[[ $action =~ ^[123]$ && ${ORCH_EVAL_CONFIRM:-} == YES ]] || exit 2
n=$action
args=(--source "$root/fixture")
if (( n > 1 )); then
  prev=$((n-1))
  test -f "passed.$prev"
  cmp "expected.$prev" workspace/release.txt
  args=(--resume-from "Release-run-$prev")
fi
mkdir "intent.$n"
date -u +%FT%TZ >"intent.$n/start"
orch run --id Release --assignment edit --host "$agent" --native-opt-in --timeout 150s \
  --workspace "$root/workspace" --checkpoint-dir "$root/state" --native-model "$model" \
  --budget-nusd 5000000000 --reserve-nusd 1000000000 --prompt-file "$root/prompt.$n" \
  "${args[@]}" >"turn.$n.json" 2>"intent.$n/stderr"
date -u +%FT%TZ >"intent.$n/end"
orch budget --id Release --details >"budget.$n.json"
jq -e --argjson n "$n" --arg basis "$basis" --arg host "$agent" --arg model "$model" '
 .result | .turns==$n and .held_nusd==0 and .remaining_nusd>=0 and
 (.remaining_nusd+.reported_nusd+.estimated_nusd==5000000000) and
 ([.entries[].generation]==[range($n)]) and
 all(.entries[]; .host==$host and .model==$model and .basis==$basis and .outcome=="exited" and .observed_nusd>0)' "budget.$n.json" >/dev/null
cmp "expected.$n" workspace/release.txt
cmp fixture/check.sh workspace/check.sh
touch "passed.$n"
jq '.result|{turns,reported_nusd,estimated_nusd,remaining_nusd}' "budget.$n.json"
