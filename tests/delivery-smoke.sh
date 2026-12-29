#!/usr/bin/env bash
# Local FR23 conformance. Only disposable keys, loopback and temporary databases.
set -euo pipefail
umask 077
bin=$(realpath "${1:-var/bin/orch}")
work=$(mktemp -d)
pid=
stop_receiver() {
  if [[ -n $pid ]]; then
    kill -TERM "$pid" 2>/dev/null || true
    wait "$pid" || true
    pid=
  fi
}
sender_pid=
cleanup() {
  if [[ -n $sender_pid ]]; then
    kill -TERM "$sender_pid" 2>/dev/null || true
    wait "$sender_pid" || true
  fi
  stop_receiver
  rm -f -- "$work"/{ca.key,ca.pem,ca.srl,extensions,policy,spec,server.log,first,second,receipt,provider}
  rm -f -- "$work"/{receiver,sender}.{key,csr,crt,json,tmp,db,db-wal,db-shm,db-journal}
  rmdir "$work"
}
trap cleanup EXIT
cd "$work"
sender() { "$bin" --json --db sender.db workflow "$@"; }
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 1 -subj /CN=fixture -keyout ca.key -out ca.pem 2>/dev/null
echo 'subjectAltName=IP:127.0.0.1' >extensions
for role in sender receiver; do
  openssl req -new -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -subj "/CN=$role" -keyout "$role.key" -out "$role.csr" 2>/dev/null
  openssl x509 -req -in "$role.csr" -CA ca.pem -CAkey ca.key -CAcreateserial -days 1 -extfile extensions -out "$role.crt" 2>/dev/null
done
printf '{"version":1,"workspace_root":"%s","timeout_seconds":5,"max_attempts":1,"rules":[{"actor":"controller","action":"invoke","resource":"contains","effect":"allow"}]}' "$work" >policy
echo '{"version":1,"id":"W","input":"private text","steps":[{"tool":"contains","match":"text"}]}' >spec
args=(--session daily --profile policy --spec spec --count 2)
contract=$(sender schedule "${args[@]}" --every 1s --at 2025-01-01T00:00:00Z | jq -er '.result.occurrences[0].contract_digest')
address=127.0.0.1:$((20000 + RANDOM))
grant() {
  local role=$1 peer=$2 pin
  pin=$(openssl x509 -in "$peer.crt" -outform DER | sha256sum | cut -d' ' -f1)
  jq -n --arg base "$work" --arg role "$role" --arg peer "sha256:$pin" --arg contract "$contract" --arg endpoint "https://$address" \
    '{version:1, channel:"team", sessions:["daily.1","daily.2"],contract_digest:$contract,endpoint:$endpoint,peer_digest:$peer,expires:(now+180|todate),ca:($base+"/ca.pem"),certificate:($base+"/"+$role+".crt"),private_key:($base+"/"+$role+".key")}' >"$role.json"
}
grant receiver sender
grant sender receiver
start_receiver() {
  # Finish database migrations before timing socket readiness.
  "$bin" --json --db "${1:-receiver.db}" workflow history --limit 1 >/dev/null
  "$bin" --json --db "${1:-receiver.db}" workflow receive --listen "$address" --channel receiver.json >server.log &
  pid=$!
  for _ in {1..100}; do
    kill -0 "$pid"
    if (exec 3<>"/dev/tcp/${address%:*}/${address#*:}") 2>/dev/null; then return; fi
    sleep 0.05
  done
  return 1
}
start_receiver
sender deliver --ready --channel sender.json | jq -e '.result.pending==["daily.1","daily.2"] and .result.receipts=={}' >/dev/null
"$bin" --json --db sender.db workflow deliver --follow --channel sender.json >first &
sender_pid=$!
sender tick "${args[@]}" | jq -e '.result.executed=="daily.1" and .result.next=="daily.2"' >/dev/null
sender deliver --ready --channel sender.json | jq -e '.result.pending==["daily.2"] and (.result.receipts["daily.1"]|startswith("sha256:"))' >/dev/null
sender cancel --session daily.2 >/dev/null
# A new timer process and a restarted waiter must both skip the settled work.
sender tick "${args[@]}" | jq -e '.result.executed=="" and .result.next==""' >/dev/null
sender wait "${args[@]}" >/dev/null
wait "$sender_pid"
sender_pid=
jq -e '.result.receipts["daily.2"]=="cancelled" and (.result.receipts["daily.1"]|startswith("sha256:"))' first >/dev/null
stop_receiver
start_receiver
sender deliver --channel sender.json >second
cmp first second
sender deliver --ready --channel sender.json | jq -e --slurpfile prior first '.result.pending==[] and .result.receipts==$prior[0].result.receipts' >/dev/null
"$bin" --json --db receiver.db workflow inbox --channel team --session daily.1 >receipt
jq -e '.result.state=="verified" and (.result|length)==7' receipt >/dev/null
if grep -q 'private text' receipt; then exit 1; fi
if "$bin" --json --db receiver.db workflow inbox --channel team --session daily.2 >/dev/null; then exit 1; fi
# The remote controller has its own schedule. A delivery grant confers no control.
"$bin" --json --db receiver.db workflow schedule "${args[@]}" --every 1s --at 2025-01-01T00:00:00Z >/dev/null
set_mode() {
  jq --arg mode "$2" '.mode=$mode' "$1.json" >"$1.tmp"
  mv "$1.tmp" "$1.json"
}
set_mode sender supervise
if sender cancel --remote sender.json --session daily.1 >/dev/null; then exit 1; fi
set_mode receiver observe
sender status --remote sender.json --session daily.1 | jq -e '.result.state=="scheduled"' >/dev/null
if sender cancel --remote sender.json --session daily.1 >/dev/null; then exit 1; fi
# Observe transitions live, with a bounded wait and no worker content.
watch_session() {
  : >second
  timeout 12 "$bin" --json --db sender.db workflow events --remote sender.json --session "$1" --follow >first 2>second &
  sender_pid=$!
  for _ in {1..80}; do
    if [[ -s second ]]; then break; fi
    sleep 0.05
  done
  jq -se 'length==1 and .[0].state=="scheduled" and .[0].sequence==1' second >/dev/null
}
watch_session daily.2
set_mode receiver deliver
if wait "$sender_pid"; then exit 1; fi
sender_pid=
jq -e '.error.kind=="delivery_refused"' first >/dev/null
set_mode receiver observe
watch_session daily.1
set_mode receiver supervise
sender cancel --remote sender.json --session daily.1 | jq -e '.result.state=="cancelled"' >/dev/null
wait "$sender_pid"
sender_pid=
jq -se 'map(.state)==["scheduled","cancelled"] and map(.sequence)==[1,2]' second >/dev/null
jq -e '.result.cursor==2 and .result.state=="cancelled"' first >/dev/null
sender events --remote sender.json --session daily.1 --after 1 |
  jq -e '.result.cursor==2 and [.result.events[].state]==["cancelled"]' >/dev/null
sender status --session daily.1 | jq -e '.result.state=="verified"' >/dev/null
# A worker receives only the reviewed contract and never a remote command.
worker_args=(--session remote --profile policy --spec spec)
owner() { "$bin" --json --db receiver.db workflow "$@"; }
owner schedule "${worker_args[@]}" --worker --at 2025-01-01T00:00:00Z --budget-nusd 20 --reserve-nusd 10 >/dev/null
for role in receiver sender; do
  jq '.mode="worker" | .sessions=["remote"]' "$role.json" >"$role.tmp"
  mv "$role.tmp" "$role.json"
done
sender work "${worker_args[@]}" --channel sender.json >first
attempt=$(jq -er 'select(.result.state=="reported" and .result.passed) | .result.attempt' first)
owner result --session remote | jq -e --slurpfile proof first '.result.state=="reported" and .result.report_digest==$proof[0].result.report_digest' >/dev/null
owner status --session remote | jq -e '.result.budget.held_nusd==10' >/dev/null
if sender work "${worker_args[@]}" --channel sender.json >/dev/null; then exit 1; fi
stop_receiver
start_receiver
sender work "${worker_args[@]}" --channel sender.json --resend "$attempt" >second
cmp first second
review=$(jq -er '.result.report_digest' first)
if owner review "${worker_args[@]}" --report-digest "$review" --output-digest "$contract" >/dev/null; then exit 1; fi
expected="sha256:$(printf 'private text' | sha256sum | cut -d' ' -f1)"
owner review "${worker_args[@]}" --report-digest "$review" --output-digest "$expected" | jq -e '.result.state=="verified"' >/dev/null
sender work "${worker_args[@]}" --channel sender.json --resend "$attempt" >/dev/null
owner status --session remote | jq -e '.result.state=="verified"' >/dev/null
# Billing is owner-only. The sender cannot settle a remote reservation.
printf 'fixture billing line' >receipt
owner settle --session remote --contract-digest "$contract" --report-digest "$review" --receipt receipt --charged-nusd 6 |
  jq -e '.result.budget | .held_nusd==0 and .charged_nusd==6 and .remaining_nusd==14' >/dev/null
grant sender receiver
rm receiver.json
if sender deliver --channel sender.json >/dev/null; then exit 1; fi
# A failed assertion is a reportable negative result, never a passing one.
echo '{"version":1,"id":"W","input":"sample","steps":[{"tool":"contains","match":"absent"}]}' >spec
worker_args=(--session negative --profile policy --spec spec)
contract=$(owner schedule "${worker_args[@]}" --worker --at 2025-01-01T00:00:00Z --budget-nusd 20 --reserve-nusd 10 | jq -er '.result.contract_digest')
grant sender receiver
grant receiver sender
for role in receiver sender; do
  jq '.mode="worker" | .sessions=["negative"]' "$role.json" >"$role.tmp"
  mv "$role.tmp" "$role.json"
done
review=$(sender work "${worker_args[@]}" --channel sender.json | jq -er 'select(.result.passed==false) | .result.report_digest')
if owner review "${worker_args[@]}" --report-digest "$review" --output-digest "$expected" >/dev/null; then exit 1; fi
owner review "${worker_args[@]}" --report-digest "$review" --failed | jq -e '.result.state=="unverified"' >/dev/null
# Switch the listener to the other database for delivery of the reviewed
# negative summary. The TLS identities still have their respective roles.
stop_receiver
set_mode sender deliver
set_mode receiver deliver
start_receiver sender.db
owner deliver --ready --channel sender.json | jq -e '.result.receipts.negative|startswith("sha256:")' >/dev/null
sender inbox --channel team --session negative | jq -e '.result.state=="unverified"' >/dev/null
stop_receiver
if [[ ${ORCH_VERIFY_ISOLATION:-0} == 1 ]]; then
  # Force renewal and then revoke an active claim from the scheduler.
  printf '# orch-provider-v1\nsleep 20\nprintf ABC' >provider
  fp="sha256:$(sha256sum provider | cut -d' ' -f1)"
  jq --arg fp "$fp" '.timeout_seconds=35 | .rules[0].action="delegate" | .rules[0].resource=("delegate.uppercase@"+$fp)' policy >first
  mv first policy
  echo '{"version":1,"id":"W","input":"abc","steps":[{"tool":"delegate.uppercase"}]}' >spec
  worker_args=(--session slow --profile policy --spec spec --provider provider)
  contract=$(owner schedule "${worker_args[@]}" --worker --at 2025-01-01T00:00:00Z --budget-nusd 20 --reserve-nusd 10 | jq -er '.result.contract_digest')
  grant sender receiver
  grant receiver sender
  for role in receiver sender; do
    jq '.mode="worker" | .sessions=["slow"]' "$role.json" >"$role.tmp"
    mv "$role.tmp" "$role.json"
  done
  start_receiver
  "$bin" --json --db sender.db workflow work "${worker_args[@]}" --channel sender.json >second &
  sender_pid=$!
  first_until=0
  renewed=0
  for _ in {1..55}; do
    until=$(owner status --session slow | jq -er '.result.lease_until // 0')
    if (( first_until>0 && until>first_until )); then renewed=1; break; fi
    first_until=$until
    sleep 0.15
  done
  test "$renewed" = 1
  owner cancel --session slow | jq -e '.result.state=="stop_requested"' >/dev/null
  if wait "$sender_pid"; then exit 1; fi
  sender_pid=
  jq -e '.error.kind=="delivery_unconfirmed"' second >/dev/null
  owner status --session slow | jq -e '.result.state=="stop_requested" and .result.budget.held_nusd==10' >/dev/null
  if owner result --session slow >/dev/null; then exit 1; fi
  # A stopped remote operation precedes a local result in the same grant.
  # Restart both ends, retry delivery and verify that the hold stays intact.
  stop_receiver
  owner run --session completed --profile policy --spec spec --provider provider >/dev/null
  for role in receiver sender; do
    jq '.mode="deliver" | .sessions=["slow","completed"]' "$role.json" >"$role.tmp"
    mv "$role.tmp" "$role.json"
  done
  start_receiver sender.db
  owner deliver --ready --channel sender.json >first
  jq -e '.result.pending==[] and .result.unresolved=={"slow":"stop_requested"} and
    (.result.receipts|keys)==["completed"] and (.result.receipts.completed|startswith("sha256:"))' first >/dev/null
  stop_receiver
  start_receiver sender.db
  owner deliver --ready --channel sender.json >second
  cmp first second
  sender inbox --channel team --session completed | jq -e '.result.state=="verified"' >/dev/null
  if sender inbox --channel team --session slow >/dev/null; then exit 1; fi
  owner status --session slow | jq -e '.result.state=="stop_requested" and .result.budget.held_nusd==10' >/dev/null
fi
echo "delivery smoke: PASSED"
