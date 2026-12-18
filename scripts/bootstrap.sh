#!/usr/bin/env bash
# Toolchain preflight and local build. No OS installs; Go may download modules.
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "$root"
# shellcheck source=lib/common.sh
source "$root/scripts/lib/common.sh"

require_cmd go
require_cmd gofmt
require_cmd git
require_cmd bash
require_cmd sh

go_version=$(go env GOVERSION)
case $go_version in
  go1.2[2-9]*|go1.[3-9][0-9]*) ;;
  *) die "Go 1.22+ required, found $go_version" ;;
esac

note() { printf 'bootstrap: %s\n' "$*"; }
note "go $go_version"
note "git $(git --version)"

mkdir -p "$root/var/bin"
go build -o "$root/var/bin/orch" "$root/cmd/orch"
note "built var/bin/orch"

"$root/var/bin/orch" doctor
note "ready"
