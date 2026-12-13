# Workflows

Versioned workflow definitions: tasks, dependencies, gates and transitions.
Primitives stay small (sequence, fan-out/fan-in, gate, bounded loop, checkpoint)
until concrete cases justify more (System Design §9). ADR-004 is open: the
schema is chosen by implementing the first real case, not in advance.

**Status:** reserved. No workflow schema and no definition exists yet. The
increment B mission is the first case that will decide the format.

Not here: task execution (`internal/execution`, later) or agent assignments.
