#!/usr/bin/env bash
# Build/test the optional local bridge pair without changing the default module.
set -euo pipefail
cd "$(dirname "$0")"
bridge=$(realpath "${ORCHBRIDGE_SOURCE:-../../../7orchbridge}")
[[ -f "$bridge/sdk/go/capture.go" ]]
tmp=$(mktemp -d)
cleanup_bridge_module() {
  rm -f "$tmp/bridge.mod" "$tmp/bridge.sum"
  rmdir "$tmp"
}
trap cleanup_bridge_module EXIT
cp go.mod "$tmp/bridge.mod"
cp go.sum "$tmp/bridge.sum"
export GOWORK=off
go mod edit -modfile="$tmp/bridge.mod" \
  -require=github.com/Y4NN777/7codagents-orch/providers/agentzero@v0.0.0 \
  -require=github.com/Y4NN777/7orchbridge@v0.0.0 \
  -replace=github.com/Y4NN777/7codagents-orch/providers/agentzero=../../providers/agentzero \
  -replace=github.com/Y4NN777/7orchbridge="$bridge"
flags=(-modfile="$tmp/bridge.mod" -tags=agentzero)
go vet "${flags[@]}" ./...
go build "${flags[@]}" -o "${ORCH_MCP_BINARY:?set an absolute output path}" .
go test "${flags[@]}" -race -count=1 -v ./...
