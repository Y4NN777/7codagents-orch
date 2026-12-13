# Hooks

Host hook assets: pre/post tool hooks, guard rails and lifecycle callbacks that
a native host can load. A hook is advisory unless its enforcement is
demonstrated; managed mode must not rely on a host hook for a mandatory gate.

**Status:** reserved. No hook is installed or tested. The embedded-mode work in
P1 decides whether a hook is worth shipping.

Not here: the managed-mode supervisor (`internal/execution`, later).
