# Hooks

Host hook assets: pre/post tool hooks, guard rails and lifecycle callbacks that
a native host can load. A hook is advisory unless its enforcement is
demonstrated; managed mode must not rely on a host hook for a mandatory gate.

This directory ships no host hook. [Native discovery](../skills/README.md#native-discovery-experiment)
checks package visibility. Managed process control lives in
[execution](../internal/execution/supervisor.go).
