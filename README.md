# 7codagents-orch

7codagents-orch is a local Go and Bash tool for running and checking
software engineering tasks with Claude Code and Codex. Define a mission,
record its acceptance criteria, prepare context for an agent and inspect
the evidence before approving the result.

**Development status.** The [first managed mission](docs/socle.md) passed
on Linux. [P1–P7](docs/goals/2026-12-29-p1-p7.md) provide local workflows,
skills and experiments. The [implementation review](docs/implementation.md)
maps each requirement to the available code and remaining work.
The [managed integration checks](docs/verification/managed-integration.md)
cover reviewed session summaries, skill consolidation, offline MCP
registration and result delivery between Docker containers.
For a native mission, follow the [managed turn guide](docs/CLI.md#managed-native-turns).
The [qualification record](docs/verification/managed-integration.md#native-checkpoint)
lists which provider sessions have resumed successfully.

## Try a mission without a provider

Use Linux with Go 1.22 or later, Bash and Git. The first build may download
Go modules. The following commands create a disposable database, record a
goal, move the mission to Ready and read its event history. They make no
model calls.

```bash
git clone https://github.com/Y4NN777/7codagents-orch.git
cd 7codagents-orch
./scripts/bootstrap.sh

demo=$(mktemp -d)
./var/bin/orch --db "$demo/state.db" mission create --id DEMO \
  --goal "Add a greeting" --criterion "C-1:Print the supplied name"
./var/bin/orch --db "$demo/state.db" mission transition --id DEMO --to Ready --expect 1
./var/bin/orch --json --db "$demo/state.db" mission events --id DEMO
```

Look for `mission.created` and `mission.transitioned`. Ready means the goal
is recorded and eligible to run. Continue with the [local fixture](docs/CLI.md#run-a-local-fixture)
to exercise execution, then [verify the artifact](docs/CLI.md#verify-and-approve-a-trusted-local-fixture).
Run `./scripts/check.sh` for the repository checks.

## What you can do

| Goal | Start here |
| --- | --- |
| Run a supervised task | [Host setup](docs/CLI.md#build-and-inspect), [policies](policies/README.md) and [native file verification](docs/CLI.md#verify-native-working-files) |
| Coordinate local work | [Bounded parallel assignments](docs/CLI.md#coordinated-local-assignments), [workflow checks](docs/CLI.md#local-workflow-checks) and [recurring workflows](docs/CLI.md#recurring-local-workflows) |
| Manage skills | [Discover packages](docs/CLI.md#portable-skill-discovery), [review changes](docs/CLI.md#review-a-profile-change), [trace usage and evidence](docs/CLI.md#mission-skill-feedback) and [compare versions](docs/CLI.md#matched-skill-evaluation) |
| Reuse project knowledge | [Scoped notes and session search](docs/CLI.md#scoped-mission-memory), [mission graphs](docs/CLI.md#mission-knowledge-graph) and [token budgets](docs/CLI.md#token-budgets-and-local-context) |
| Compare model inputs | [Markdown, JSON and TOON](docs/CLI.md#adaptive-context), [cost-aware selection](docs/CLI.md#cost-aware-selection) and [recorded trials](evals/README.md) |

## Native execution and limits

Native launches require explicit opt-in, a deadline, a configured client
and a working isolation boundary. They can incur charges. The native
boundary limits filesystem writes while leaving the host root readable
and the network available. Keep untrusted work and private credentials
separate. See the [CLI guide](docs/CLI.md) and [security guidance](SECURITY.md).

[Managed native turns](docs/CLI.md#managed-native-turns) support opt-in
encrypted checkpoints, mission budgets and SQLite cost history.
An operator can [redirect the next turn](docs/CLI.md#redirecting-a-native-mission)
with a reviewed prompt or compiled context. A [dedicated mTLS grant](docs/CLI.md#authorizing-a-remote-redirect) can authorize one remote request.
[Final billing](docs/CLI.md#native-billing-reconciliation) reconciles
individual charges and keeps provider estimates available for comparison.
Process restarts require the same profile and protected state. [Git integration](docs/CLI.md#concurrent-git-integration)
combines disjoint worker commits on a dedicated reference with rollback.
[Batch preparation](docs/CLI.md#integrating-approved-batch-results) builds
sibling commits from approved task outputs and checks their digests.
[Edit bundles](docs/CLI.md#deletions-and-executable-modes) pin the original
Git blob and mode for deletions and executable changes.
A [remote worker](docs/CLI.md#distributed-workflow-leases) can claim budgeted work over mutual TLS and submit a report for local review.
[Workflow events](docs/CLI.md#workflow-events) let an operator follow a local or remote session and resume after disconnection.
A [delivery channel](docs/CLI.md#result-delivery) can send workflow summaries to another controller over mutual TLS.
The [optional process provider](docs/CLI.md#optional-process-provider)
supports [scoped MCP tools](docs/CLI.md#scoped-mcp-tools) through a deterministic fixture. Workflow provider tools can also run in [isolated Docker containers](docs/CLI.md#docker-provider-execution).

[7orchbridge](https://github.com/Y4NN777/7orchbridge) owns the Agent Zero runtime integration.
The [optional bridge build](docs/CLI.md#agent-zero-browser-capture) supports verified local browser captures over MCP
and [opt-in message delegation](docs/CLI.md#agent-zero-message-delegation).
The [local qualification](docs/implementation.md#agent-zero-discovery-boundary) also covers context persistence and grant withdrawal.
Model-backed delegation and automatic delivery to a shared branch remain open.

## Design and contribution

- [Product requirements](docs/01-PRD.md) and [acceptance criteria](docs/02-SRS.md)
- [System design](docs/SYSTEM_DESIGN.md), [architecture](docs/ARCHITECTURE.md) and [decisions](docs/socle.md)
- [Verification records](docs/verification/) and [remaining integration work](docs/goals/2026-12-29-p1-p7.md#recommended-order-and-exit-checks)
- [Contributing](CONTRIBUTING.md), [engineering instructions](AGENTS.md) and [AI use](AI_USAGE.md)
