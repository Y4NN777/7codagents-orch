#!/usr/bin/env bash
# Explicit opt-in reproducible verification of the real isolation boundary.
# Runs local commands only: no provider call, no credentials are read or
# copied. Never called by scripts/check.sh or CI. Requires a working launcher
# (bwrap by default, or ORCH_ISOLATION); fails closed when the boundary probe
# fails, for example on a host where unprivileged user namespaces are blocked.
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "$root"

refuse() { printf 'verify-isolation: REFUSED: %s\n' "$*" >&2; exit 2; }
fail() { printf 'verify-isolation: FAIL: %s\n' "$*" >&2; exit 1; }

[[ ${ORCH_VERIFY_ISOLATION:-} == 1 ]] || refuse "set ORCH_VERIFY_ISOLATION=1 to run the local boundary verification (no provider call)"
command -v go >/dev/null 2>&1 || fail "go is required"
launcher=${ORCH_ISOLATION:-bwrap}
command -v "$launcher" >/dev/null 2>&1 || fail "isolation launcher '$launcher' is not in PATH; install it or set ORCH_ISOLATION"
launcher_path=$(command -v "$launcher")

mkdir -p var/bin
go build -o var/bin/orch ./cmd/orch
bin=$root/var/bin/orch

tag="orch-verify-$$-$(date +%s)"
work=$(mktemp -d "${TMPDIR:-/tmp}/orch-isolation.XXXXXX")
chmod 700 "$work"
db=$work/state.db
ws=$work/ws
host_marker="/tmp/orch-isolation-host-marker-$tag"
boundary_tmp_escape="/tmp/orch-isolation-boundary-escape-$tag"
host_project_escape="$root/var/orch-isolation-escape-$tag"
etc_escape="/etc/orch-isolation-escape-$tag"

cleanup() {
  rm -rf -- "$work"
  rm -f -- "$host_marker" "$host_project_escape" "$boundary_tmp_escape"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

# Host-side /tmp marker that must not be visible through the fresh boundary /tmp.
printf 'host-only\n' >"$host_marker"

orch_json() {
  "$bin" --json --db "$db" "$@"
}

orch_json mission create --id M-VERIFY --goal "verify real isolation boundary" \
  --criterion "C-1:writes confined to workspace" >/dev/null ||
  fail "mission create refused"
orch_json mission transition --id M-VERIFY --to Ready --expect 1 >/dev/null ||
  fail "mission transition refused"

run_out=$work/run.json
set +e
orch_json mission run --id M-VERIFY --source tests/fixtures/feature-repo --workspace "$ws" \
  --timeout 30s --host local --isolate -- \
  sh -c '
set -eu
tag=$1
host_project_escape=$2
etc_escape=$3
test -f tests/acceptance.sh || { echo "workspace_read=FAIL"; exit 10; }
echo workspace_read=ok
echo workspace-write > inside.txt
test -f inside.txt || { echo "workspace_write=FAIL"; exit 11; }
echo workspace_write=ok
if (echo nope > "$etc_escape" 2>/dev/null); then
  echo "etc_write=ALLOWED_BAD"; exit 12
else
  echo etc_write=denied
fi
if (echo nope > "$host_project_escape" 2>/dev/null); then
  echo "host_project_write=ALLOWED_BAD"; exit 13
else
  echo host_project_write=denied
fi
if [ -e "/tmp/orch-isolation-host-marker-$tag" ]; then
  echo "host_tmp_visible=YES_BAD"; exit 14
else
  echo host_tmp_visible=no
fi
if (echo nope > "/tmp/orch-isolation-boundary-escape-$tag" 2>/dev/null); then
  echo boundary_tmp_write=ok
else
  echo "boundary_tmp_write=FAIL"; exit 15
fi
test -r /etc/os-release || { echo "root_readable=FAIL"; exit 16; }
echo root_readable=yes
echo "inside_netns=$(readlink /proc/self/ns/net)"
echo "inside_pidns=$(readlink /proc/self/ns/pid)"
echo "inside_userns=$(readlink /proc/self/ns/user)"
' sh "$tag" "$host_project_escape" "$etc_escape" >"$run_out" 2>&1
status=$?
set -e
if (( status != 0 )); then
  cat "$run_out" >&2
  fail "mission run --host local --isolate exited $status (isolated execution was refused or failed)"
fi

[[ -f $ws/.orch/stdout.log ]] || fail "worker stdout log missing"
[[ -f $ws/.orch/stderr.log ]] || fail "worker stderr log missing"
[[ -f $ws/inside.txt ]] || fail "workspace write missing after run"
[[ ! -e $boundary_tmp_escape ]] || fail "boundary /tmp write escaped to host /tmp"
[[ ! -e $host_project_escape ]] || fail "host project write escaped to the repository"
[[ ! -e $etc_escape ]] || fail "write to /etc escaped the boundary"

inside=$(cat "$ws/.orch/stdout.log")
has() {
  local text=$1 needle
  shift
  for needle in "$@"; do
    case $text in
      *"$needle"*) ;;
      *) fail "missing '$needle' in worker output: $text" ;;
    esac
  done
}
has "$inside" 'workspace_read=ok' 'workspace_write=ok' 'etc_write=denied' \
  'host_project_write=denied' 'host_tmp_visible=no' 'boundary_tmp_write=ok' 'root_readable=yes'

# Namespace comparison: inside must be in a different PID namespace and the
# same network namespace (the boundary is not a network isolation boundary).
outside_netns=$(readlink /proc/self/ns/net)
outside_pidns=$(readlink /proc/self/ns/pid)
inside_netns=$(printf '%s\n' "$inside" | sed -n 's/^inside_netns=//p' | head -1)
inside_pidns=$(printf '%s\n' "$inside" | sed -n 's/^inside_pidns=//p' | head -1)
inside_userns=$(printf '%s\n' "$inside" | sed -n 's/^inside_userns=//p' | head -1)
[[ -n $inside_netns && $inside_netns == "$outside_netns" ]] ||
  fail "network namespace changed (inside=$inside_netns outside=$outside_netns); boundary is expected not to isolate the network"
[[ -n $inside_pidns && $inside_pidns != "$outside_pidns" ]] ||
  fail "PID namespace was not changed (inside=$inside_pidns outside=$outside_pidns)"

attempts=$(orch_json mission attempts --id M-VERIFY)
case $attempts in
  *'"argv"'*"$launcher_path"*) ;;
  *) fail "recorded attempt argv does not contain the resolved boundary $launcher_path" ;;
esac
case $attempts in
  *'"--bind"'*"$ws"*) ;;
  *) fail "recorded attempt argv does not bind the workspace" ;;
esac

printf 'verify-isolation: date_utc=%s host=%s kernel=%s launcher=%s (%s)\n' \
  "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$(uname -srm)" "$(uname -r)" "$launcher_path" \
  "$("$launcher_path" --version 2>&1 | head -1)"
if command -v sysctl >/dev/null 2>&1; then
  printf 'verify-isolation: userns_restrict_sysctl=%s\n' \
    "$(sysctl -n kernel.apparmor_restrict_unprivileged_userns 2>/dev/null || echo unavailable)"
fi
printf '%s\n' "$inside"
printf 'verify-isolation: outside_netns=%s outside_pidns=%s inside_userns=%s\n' \
  "$outside_netns" "$outside_pidns" "$inside_userns"
printf 'verify-isolation: outside_workspace_file=present host_tmp_escape=absent host_project_escape=absent host_etc_escape=absent\n'
printf 'verify-isolation: attempt_argv includes launcher and workspace bind; workspace=%s\n' "$ws"

# Optional local CLI probes: they run --version and the harmless boundary
# probe only, never a provider call. Unsupported is reported, not hidden.
for adapter in claude codex; do
  set +e
  probe=$(orch_json host probe --adapter "$adapter" 2>&1)
  probe_status=$?
  set -e
  printf 'verify-isolation: host_probe adapter=%s exit=%d result=%s\n' \
    "$adapter" "$probe_status" "$probe"
done

printf 'verify-isolation: PASSED (no provider call, no credentials used)\n'
