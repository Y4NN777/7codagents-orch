# Workflows

The CLI accepts a [version 1 workflow](../docs/CLI.md#local-workflow-checks)
with an input and ordered typed steps. The [Go implementation](../internal/workflow/workflow.go)
checks permissions before execution. The [optional process provider](../docs/CLI.md#optional-process-provider)
adds two deterministic operations. [One-time](../docs/CLI.md#one-time-scheduling-and-supervision) and
[recurring schedules](../docs/CLI.md#recurring-local-workflows) require a
foreground waiter. Completed local reports persist in SQLite.

The [batch controller](../internal/coordination) handles bounded parallel
assignments separately. This directory contains no reusable workflow
definitions. ADR-004 in the [decision record](../docs/socle.md#decisions)
remains open for general branching, loops, approval gates and checkpoints.
