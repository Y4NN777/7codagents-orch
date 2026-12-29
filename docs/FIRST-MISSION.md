# Try a mission without a provider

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
is recorded and eligible to run. Continue with the [local fixture](CLI.md#run-a-local-fixture)
to exercise execution, then [verify the artifact](CLI.md#verify-and-approve-a-trusted-local-fixture).
Run `./scripts/check.sh` for the repository checks.

## What you can do

| Goal | Start here |
| --- | --- |
| Run a supervised task | [Host setup](CLI.md#build-and-inspect), [policies](../policies/README.md) and [native file verification](CLI.md#verify-native-working-files) |
| Coordinate local work | [Bounded parallel assignments](CLI.md#coordinated-local-assignments), [workflow checks](CLI.md#local-workflow-checks) and [one-time scheduling](CLI.md#one-time-scheduling-and-supervision) |
| Manage skills | [Discover packages](CLI.md#portable-skill-discovery), [review changes](CLI.md#review-a-profile-change) and [compare versions](CLI.md#matched-skill-evaluation) |
| Reuse project knowledge | [Scoped notes](CLI.md#scoped-mission-memory), [mission graphs](CLI.md#mission-knowledge-graph) and [token budgets](CLI.md#token-budgets-and-local-context) |
| Compare model inputs | [Markdown, JSON and TOON](CLI.md#adaptive-context), [cost-aware selection](CLI.md#cost-aware-selection) and [recorded trials](../evals/README.md) |

## Native execution and limits

Native launches require explicit opt-in, a deadline, a configured client
and a working isolation boundary. They can incur charges. The native
boundary limits filesystem writes while leaving the host root readable
and the network available. Keep untrusted work and private credentials
separate. See the [CLI guide](CLI.md) and [security guidance](../SECURITY.md).

The [Go controller](CLI.md#durable-controller-restart) can restore
encrypted state for a verified native session. The standalone mission CLI
does not resume native sessions. It can read reviewed cost histories.
Automatic cost recording is exercised by the native evaluation harness.
The [optional process provider](CLI.md#optional-process-provider)
uses a deterministic fixture. Authenticated external delegation and
general source merging are still open.
