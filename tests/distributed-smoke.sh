#!/usr/bin/env bash
# Invoked by TestDistributedPeers inside a disposable Go test directory.
set -euo pipefail
umask 077
bin=${ORCH_DISTRIBUTED_BINARY:?}
test -x "$bin"
mkdir fixture
cd fixture
image=$(docker image inspect debian:bookworm-slim --format '{{.Id}}')
export ORCH_IMAGE="$image" ORCH_USER="$(id -u):$(id -g)"
cat >compose.yaml <<'YAML'
x-peer: &peer
  image: ${ORCH_IMAGE}
  pull_policy: never
  read_only: true
  user: ${ORCH_USER}
  cap_drop: [ALL]
  security_opt: [no-new-privileges]
  working_dir: /state
  command: ["sleep", "600"]
  stop_grace_period: 1s
services:
  controller:
    <<: *peer
    volumes: ["${ORCH_DISTRIBUTED_BINARY}:/orch:ro", "./controller:/state"]
  worker:
    <<: *peer
    volumes: ["${ORCH_DISTRIBUTED_BINARY}:/orch:ro", "./worker:/state"]
networks:
  default:
    internal: true
YAML
project="orch-$(openssl rand -hex 10)"
compose() { docker compose --project-name "$project" --file "$PWD/compose.yaml" "$@"; }
trap 'compose down' EXIT
stop_peer() { compose stop "$1"; }
start_peer() { compose up --no-deps --force-recreate -d "$1"; }
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 1 -subj /CN=fixture -keyout ca.key -out ca.pem 2>/dev/null
for role in controller worker; do
  mkdir "$role"
  cp ca.pem "$role/"
  echo "subjectAltName=DNS:$role" >extensions
  openssl req -new -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -subj "/CN=$role" -keyout "$role/local.key" -out "$role.csr" 2>/dev/null
  openssl x509 -req -in "$role.csr" -CA ca.pem -CAkey ca.key -CAcreateserial -days 1 -extfile extensions -out "$role/local.crt" 2>/dev/null
  echo '{"version":1,"workspace_root":"/state","timeout_seconds":5,"max_attempts":1,"rules":[{"actor":"controller","action":"invoke","resource":"contains","effect":"allow"}]}' >"$role/policy"
  echo '{"version":1,"id":"W","input":"private text","steps":[{"tool":"contains","match":"text"}]}' >"$role/spec"
  start_peer "$role"
done
command_args=(/orch --json --db local.db workflow)
owner() { compose exec -T controller "${command_args[@]}" "$@"; }
worker() { compose exec -T worker "${command_args[@]}" "$@"; }
listen() {
  local receiver=${1:-controller} sender=${2:-worker}
  compose exec -T -d "$receiver" "${command_args[@]}" receive --listen 0.0.0.0:8443 --channel grant
  compose exec -T "$sender" bash -c 'for i in {1..80}; do if (exec 3<>/dev/tcp/$1/8443) 2>/dev/null; then exit 0; fi; sleep 0.1; done; exit 1' bash "$receiver"
}
common=(--profile policy --spec spec)
at=(--at 2025-01-01T00:00:00Z)
task=(--session remote "${common[@]}")
contract=$(owner schedule "${task[@]}" --worker "${at[@]}" --budget-nusd 20 --reserve-nusd 10 | jq -er '.result.contract_digest')
target=controller
series=false
grant() {
  local role=$1 peer=$2 mode=$3 pin
  pin=$(openssl x509 -in "$peer/local.crt" -outform DER | sha256sum | cut -d' ' -f1)
  jq -n --arg target "$target" --argjson series "$series" --arg mode "$mode" --arg peer "sha256:$pin" --arg contract "$contract" \
    '{version:1,mode:$mode,channel:"team",contract_digest:$contract,
      sessions:(if $series then ["check.1","check.2"] elif $mode=="deliver" then ["daily.1","daily.2"] else ["remote","daily.1","daily.2"] end),
      endpoint:("https://"+$target+":8443"),peer_digest:$peer,expires:(now+300|todate),
      ca:"/state/ca.pem",certificate:"/state/local.crt",private_key:"/state/local.key"}' >"$role/next"
  mv "$role/next" "$role/grant"
}
channel() { grant controller worker "$1"; grant worker controller "$1"; }
channel worker
listen
worker work "${task[@]}" --channel grant >first
attempt=$(jq -er 'select(.result.state=="reported" and .result.passed) | .result.attempt' first)
owner status --session remote | jq -e '.result.budget.held_nusd==10' >/dev/null
# Replace both containers and retry only the stored report.
for role in controller worker; do stop_peer "$role"; start_peer "$role"; done
listen
worker work "${task[@]}" --channel grant --resend "$attempt" >second
cmp first second
review=$(jq -er '.result.report_digest' first)
expected="sha256:$(printf 'private text' | sha256sum | cut -d' ' -f1)"
owner review "${task[@]}" --report-digest "$review" --output-digest "$expected" | jq -e '.result.state=="verified"' >/dev/null
channel observe
worker events --remote grant --session remote --after 1 |
  jq -e '.result.cursor==4 and [.result.events[].state]==["leased","reported","verified"]' >/dev/null
worker status --remote grant --session remote | jq -e '.result.state=="verified"' >/dev/null
daily=(--session daily "${common[@]}" --count 2)
owner schedule "${daily[@]}" --every 1s "${at[@]}" >/dev/null
grant worker controller supervise
if worker cancel --remote grant --session daily.2 >error; then exit 1; fi
jq -e '.error.kind=="delivery_refused"' error >/dev/null
channel supervise
worker cancel --remote grant --session daily.2 | jq -e '.result.state=="cancelled"' >/dev/null
# Identical session IDs in the other database have independent state.
worker schedule "${daily[@]}" --every 1s "${at[@]}" --budget-nusd 15 --reserve-nusd 10 >/dev/null
worker tick "${daily[@]}" | jq -e '.result.executed=="daily.1"' >/dev/null
channel deliver
stop_peer controller
# The offline timer must preserve the hold across worker replacement.
stop_peer worker
start_peer worker
if worker tick "${daily[@]}" >error; then exit 1; fi
jq -e '.error.kind=="budget"' error >/dev/null
worker status --session daily.2 | jq -e '.result.state=="scheduled" and .result.budget.held_nusd==10 and .result.budget.remaining_nusd==5' >/dev/null
digest=$(worker result --session daily.1 | jq -er '.result.report_digest')
printf 'first occurrence fixture charge' >worker/bill
settle_first() {
  worker settle --session daily.1 --contract-digest "$contract" --report-digest "$digest" --receipt bill --charged-nusd 5 |
    jq -e '.result.budget | .charged_nusd==5 and .remaining_nusd==10 and .held_nusd==0' >/dev/null
}
settle_first
stop_peer worker
start_peer worker
settle_first
worker tick "${daily[@]}" | jq -e '.result.executed=="daily.2"' >/dev/null
if worker deliver --ready --channel grant >error; then exit 1; fi
jq -e '.error.kind=="delivery_unconfirmed"' error >/dev/null
start_peer controller
listen
worker deliver --ready --channel grant >first
jq -e '.result.pending==[] and (.result.receipts|keys)==["daily.1","daily.2"] and all(.result.receipts[]; startswith("sha256:"))' first >/dev/null
stop_peer controller
start_peer controller
listen
worker deliver --ready --channel grant >second
cmp first second
worker status --session daily.2 | jq -e '.result.budget | .charged_nusd==5 and .held_nusd==10 and .remaining_nusd==0' >/dev/null
for session in daily.1 daily.2; do
  owner inbox --channel team --session "$session" >receipt
  jq -e '.result.state=="verified"' receipt >/dev/null
  if grep -q 'private text' receipt; then exit 1; fi
done
owner status --session daily.2 | jq -e '.result.state=="cancelled"' >/dev/null

# Exercise a recurring remote failure through the opposite delivery direction.
for role in controller worker; do
  jq '.rules += [{actor:"controller",action:"invoke",resource:"replace",effect:"allow"}]' "$role/policy" >"$role/extended"
  jq '.steps=[{tool:"replace",match:"text",with:"result"},{tool:"contains",match:"text"}]' "$role/spec" >"$role/negative"
done
series=true
inputs=(--profile extended --spec negative)
contract=$(owner schedule --session check "${inputs[@]}" --worker "${at[@]}" --count 2 --every 1s \
  --budget-nusd 15 --reserve-nusd 10 | jq -er '.result.occurrences[0].contract_digest')
channel worker
negative() {
  local session=$1 report
  worker work --session "$session" "${inputs[@]}" --channel grant >failed
  report=$(jq -er 'select(.result.state=="reported" and .result.passed==false) | .result.report_digest' failed)
  local args=(--session "$session" "${inputs[@]}" --report-digest "$report")
  if owner review "${args[@]}" --output-digest "$expected" >error; then exit 1; fi
  jq -e '.error.kind=="verification_required"' error >/dev/null
  owner review "${args[@]}" --failed | jq -e '.result.state=="unverified" and .result.budget.held_nusd==10' >/dev/null
  printf '%s' "$report" >"$session.digest"
}
negative check.1
for role in controller worker; do stop_peer "$role"; start_peer "$role"; done
listen
if worker work --session check.2 "${inputs[@]}" --channel grant >error; then exit 1; fi
jq -e '.error.kind=="delivery_refused"' error >/dev/null
owner status --session check.2 | jq -e '.result.state=="scheduled" and .result.budget.remaining_nusd==5' >/dev/null
printf 'remote occurrence charge' >controller/bill
owner settle --session check.1 --contract-digest "$contract" --report-digest "$(cat check.1.digest)" \
  --receipt bill --charged-nusd 5 | jq -e '.result.budget.remaining_nusd==10' >/dev/null
negative check.2
target=worker
channel deliver
listen worker controller
owner deliver --ready --channel grant >first
jq -e '.result.pending==[] and (.result.receipts|keys)==["check.1","check.2"]' first >/dev/null
stop_peer worker
start_peer worker
listen worker controller
owner deliver --ready --channel grant >second
cmp first second
for session in check.1 check.2; do
  worker inbox --channel team --session "$session" >receipt
  jq -e --arg report "$(cat "$session.digest")" '.result.state=="unverified" and .result.report_digest==$report' receipt >/dev/null
  if grep -q 'private' receipt; then exit 1; fi
done
echo 'distributed smoke: PASSED'
