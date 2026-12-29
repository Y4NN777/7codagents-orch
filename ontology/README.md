# Ontology

Formal semantic definitions and projections: classes, typed relations, cardinality, identity, time, versions, provenance and access boundaries. See `docs/SYSTEM_DESIGN.md`, Ontology and graph model. Map provenance to PROV-O where useful; evaluate SHACL and RDF export instead of assuming a graph server.

Retain the six views: engineering, code, execution, agent, knowledge and evidence. The v0.6 domain adds provider bindings, external environments and sessions, delegation, invocation and resource leases. Project these into existing views: providers expose capabilities; assignments initiate operations; sessions execute them; leases govern resources; artifacts and evidence retain source, revision and operation identity. A provider claim is not a verified fact. Enforce scope and freshness for projected records.

## Mission projection

The [context vocabulary](context.ttl) and [SHACL shapes](context-shapes.ttl)
cover the first read-only projection from the controller journal. Project,
Task and Decision use the namespace in the [historical MISHKAN v1 ontology](https://github.com/Y4NN777/7codagents-orch/blob/103c7245c567f5d9fc20fef95a9d211e078c9b04/payload/mishkan/ontology.ttl).
Verification decisions describe recorded verdicts. They do not grant approval.
Only controller receipts bind evidence to artifacts. Re-run the query to
check whether the artifact still matches. Current status and recorded
verdict can differ. Local task, note and run identifiers are namespaced
by project and mission in Turtle. Revision denotes the projection snapshot.

Use `orch --json mission graph --project P --id M --format turtle` and
extract the decoded `result.turtle` string for RDF tooling. Validate the
complete graph before narrowing the view. A bounded neighborhood may
omit required neighbors. Example with the optional pySHACL CLI installed:

```bash
pyshacl -s ontology/context-shapes.ttl -e ontology/context.ttl mission.ttl
```

The projection uses the existing relational journal. The namespace supplied
by the operator is a label, never an access grant. It does not import
external MISHKAN records, infer cross-project links or run a graph server.

Not here: the SQLite schema (ADR-001) or retrieval code.

### Knowledge version identity

The mission's `references` edge and a run's `uses` edge point to the
same node for an identical scope, note ID, revision and digest. Its ID
has the form `Knowledge:scope:id:revision@digest`. Selection is recorded
on the edge. The node stays `untrusted` even when selected. For
`mission graph --from`, an older ID without the digest resolves only
when the visible version is unique. Use a full ID when comparing
versions. Current permissions and source freshness are checked before
building the projection.

### Skill evidence

A `SkillObservation` belongs to one run (`observedIn`) and one selected
instruction version (`forSkill`). The existing run-to-version `uses`
edge records inclusion. A separate `reportedBy` edge records the
optional self-report. For example, a worker can report `skipped` even
if the artifact passes. The `checkedBy` edge targets the criterion
evidence in the latest matching verification for that run. The graph
retains old verification events as history. It drops this edge when
the workspace changes and omits affected skill observations when
source authorization is lost. SHACL validates graph structure. The
controller checks run identity, receipt currency and source permissions.
