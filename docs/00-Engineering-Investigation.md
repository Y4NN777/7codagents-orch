# 7software-agent-orch — Engineering Investigation

**Mission 001 · Consolidation 0.1 · 2026-12-13**  
**Status:** working research baseline; not an exhaustive audit or experimental validation.

## 1. Purpose and method

Recover useful engineering philosophies, capabilities and implementation mechanisms from MISHKAN (7claude-cfg) and gstack; investigate relevant research and open standards; map them to a Go + Bash implementation without blindly porting their complexity. The investigation precedes product decisions.

Evidence classes: **observed** means inspected source or repository inventory; **reported** means a claim in upstream documentation or research; **candidate** means a proposed design or dependency; **unverified** means it still needs inspection or execution. No benchmarks or integration tests were run during this investigation. Repository counts are snapshots from recursive trees, not LOC or a measure of quality. Upstream main branches can change.

## 2. Repository baseline

| Repository | Observed inventory | Main contributions |
|---|---|---|
| [MISHKAN](https://github.com/Y4NN777/7claude-cfg) | 371 tree entries; 246 payload files; 23 docs; 9 hooks; 20 workflow scripts | Engineering organization, role specialization, research, knowledge, scoped rules, QA separation, observability |
| [gstack](https://github.com/garrytan/gstack) | 6,316 tree entries; bin 233, lib 587, scripts 214, test 3,257, browse 364, docs 182 files | Operational CLI, skill contracts, browser QA, shipping, review, coordination, host adaptation, evaluation |

MISHKAN README describes 45 agents and six teams. It advertises 18 workflows, whereas its detailed catalogue and tree contain 20. Resolve this documentation drift before migration. Both README files describe MIT licensing; preserve copyright and license notices for reused material and examine transitive dependencies and NOTICE files separately.

### MISHKAN mechanism inventory

Leadership: Nehemiah (PM) and Bezalel (CTO); teams Chosheb (design), Panim (frontend), Yasad (backend/data), Mishmar (cross-cutting security), Migdal (infrastructure), Sefer (documentation). Research pipeline Jakin → Ezra → Caleb → Shaphan → Shemaiah → Baruch. Exploration is the default; execution begins once intent is clear. Roles activate on demand. Generation and evaluation are separated. Stateful operations such as production changes, push and migrations remain subject to human authority.

Knowledge: per-project Cognee work store, shared session memory, curated library and Graphify code graph; promotion governed by blast radius and engineer approval. Path-scoped rules, cached definitions, just-in-time retrieval and lean sprint state. Existing observability design: NDJSON hooks, daemon and TUI over Unix socket; passive observation, no broker, best-effort token counts. Eight tabs: Live, Agents, Workflows, Knowledge, Activity, Org-Ref, Usage, Skills. The design document still labels parts proposed while the README describes shipped packages; verify implementation before migration.

Workflows: 10 organizational (sprint close, deep research, codebase audit, migration wave, architecture panel, release readiness, init, blast radius, knowledge gap discovery, standards rollout) and 10 team workflows (design feature ship; frontend feature ship and design-system rollout; backend feature ship, data migration and schema evolution; security gate; infra change and DR drill; release notes). Portfolio governance D-010 limits workflows, retires underused ones, rejects redundant reviewer lenses and linear skills disguised as workflows.

### gstack mechanism inventory

Skills cover product discovery, plan review, design, code review, browser QA, test audit, release, docs, safety, context save/restore, learning, and more. Operational code is separated from skill text. Host-specific generated skills, tool rewrites and hooks support Claude Code and Codex; other hosts have varying tiers. Do not equate registration with actual use or enforcement. Read [hosts](https://github.com/garrytan/gstack/blob/main/docs/hosts.md), [architecture](https://github.com/garrytan/gstack/blob/main/ARCHITECTURE.md), [why gstack](https://github.com/garrytan/gstack/blob/main/docs/why-gstack.md).

## 3. Mechanism recovery and migration map

| Mechanism | Existing reference | Candidate disposition |
|---|---|---|
| Skill contracts | gstack-skill-contract; transcript-based obligations and motivated waivers | Generalize to capability contracts; distinguish trace conformance from semantic correctness |
| Decision gates | gstack-gate; stable IDs, revisions, typed options and grouped replies | Adopt revision-bound approvals; avoid repeated questions |
| Dynamic workflows | MISHKAN JS workflows; parallel, panel, pipeline, loop | Port useful patterns to typed Go primitives, not JS runtime |
| Host adaptation | gstack hosts/define-host.ts and host-specific hooks | Canonical skills + explicit per-host capability profiles and conformance tests |
| Browser | gstack persistent Chromium daemon with localhost CLI; Aside alternative | Preserve capability; compare Go CDP implementations before building browser daemon |
| Security | MISHKAN pre-write regex hooks; gstack destructive-command and freeze hooks | Keep useful detectors; isolate actual execution and clearly label enforcement vs advisory |
| Knowledge | MISHKAN Cognee, Graphify, ontology | Integrate via adapters; retain provenance and promotion governance |
| Observability | MISHKAN NDJSON; gstack transcripts, receipts, evaluation records | Normalize event model; avoid duplicating full observability products |
| Shipping | gstack review, QA, receipts, exact-head merge checks | Evidence tied to immutable revision; human-governed publication |
| Evaluation | gstack-evals and MISHKAN contract evals | Controlled baseline, ablation, negative results, cost-quality tradeoffs |

### 3.1 Contracts and gates

[gstack-skill-contract](https://github.com/garrytan/gstack/blob/main/bin/gstack-skill-contract) returns distinct states for met, unmet, unknown transcript, missing contract, not loaded and state error. Waivers count as misses for follow-up. [Skill routing and contracts](https://github.com/garrytan/gstack/blob/main/docs/skill-routing-and-contracts.md) and [skill gates](https://github.com/garrytan/gstack/blob/main/docs/skill-gates.md) describe opt-in enforcement, including stop gates. Some gates check structure of generated output rather than its correctness; some fail open. Never treat these as security boundaries.

[gstack-gate](https://github.com/garrytan/gstack/blob/main/bin/gstack-gate) validates revision-bound decision lists and rejects ambiguous or stale replies. Proposed generalization: explicit approval identity, scope, revision, expiry and evidence; carry forward approval only when its scope remains unchanged.

### 3.2 Architecture panel

[MISHKAN architecture panel](https://github.com/Y4NN777/7claude-cfg/blob/main/payload/mishkan/workflows/mishkan-architecture-panel.js): three proposals from cost, scale and simplicity priors; each reviewed by contract, threat and data specialists; rank and synthesize. Up to 13 agent calls. Observed weaknesses: title-based joining, missing reviews affecting raw score sums, model-generated scores without calibration. Candidate improvements: immutable IDs, reviewer coverage requirements, explicit rubrics, uncertainty, budget, deterministic aggregation, human arbitration for high-impact decisions. Use only when expected benefit justifies cost.

## 4. Crew and Captain — detailed source recovery

Sources: [crew README](https://github.com/garrytan/gstack/blob/main/crew/README.md), [local types](https://github.com/garrytan/gstack/blob/main/crew/lib/crew-local-types.ts), [supervision](https://github.com/garrytan/gstack/blob/main/crew/lib/crew-local-supervise.ts), [launch policy](https://github.com/garrytan/gstack/blob/main/crew/lib/crew-local-policy.ts), [CREW template](https://github.com/garrytan/gstack/blob/main/captain/templates/CREW.md), [brief](https://github.com/garrytan/gstack/blob/main/captain/templates/brief.md).

Crew local controller runs Claude Code and Codex locally in distinct Git worktrees; Captain skill installation is Capy-specific, whereas the local crew CLI can run without Capy. Distinguish these implementations. Local records include lane/run IDs, harness/model, branch/base, planned paths, prompt, allowed commands, spend cap and unknown spend, timeout, state, stop reason, PID/group and process identity, session ID, attempts, log offsets, PR and head SHA, timestamps and exit code. Source declares bounded concurrency, timeouts and budgets. Supervisor streams separate stdout/stderr, tracks spend, reserves/settles/releases budget, terminates process groups gracefully then forcibly if required. Spend readings can lag or be unknown; caps are not exact billing guarantees.

Launch policy sets host-specific arguments and restrictions; Codex workspace sandbox/network configuration and Claude tool allowlists are not equivalent guarantees. A worktree separates Git working copies, not OS access. Test actual enforcement. Never inherit unrestricted shell permissions or assume allowlists prevent malicious scripts.

Captain templates define lane ownership, scope, approved plan, read references, guard checks, budget, approval records and completion at READY rather than merge. Controller manages integration; workers do not merge. READY includes exact head SHA, failed/skipped checks, extra changes, unverified items and reports. Merge queues/trains recheck head, manage ordering and release stamping. Study these without requiring a merge train for an individual engineer.

Go mapping: os/exec + OS-specific process groups; context cancellation; bounded concurrency; transactional attempt state; Git CLI adapter; structured work assignments; revision-bound evidence; explicit approval and integration gates. Do not port the entire Capy factory.

## 5. Standards and protocol boundaries

| Standard | Candidate use | Source |
|---|---|---|
| ACP | Agent session lifecycle, capability negotiation and events | https://agentclientprotocol.com/ |
| MCP | Tools, resources, prompts | https://modelcontextprotocol.io/ |
| Agent Skills | Portable SKILL.md, scripts and references | https://agentskills.io/specification |
| AGENTS.md | Project instruction interoperability | https://agents.md/ |
| JSON Schema | Machine-readable contract validation | https://json-schema.org/ |
| PROV-O | Entity/activity/agent provenance | https://www.w3.org/TR/prov-o/ |
| SHACL | Constraints on RDF graphs | https://www.w3.org/TR/shacl/ |
| OpenTelemetry GenAI | Traces and semantic conventions | https://github.com/open-telemetry/semantic-conventions-genai |
| in-toto | Attestation statements | https://github.com/in-toto/attestation |
| SLSA | Supply-chain provenance | https://slsa.dev/ |
| TOON | Compact model-facing structured context | https://github.com/toon-format/spec |

ACP and MCP solve different problems. Adopt native host interfaces where needed; do not assume ACP provides security isolation. Skills stay usable independently; companion contracts/evals must not break standard skill format. Validate actual protocol versions and SDK compatibility before adoption.

Formats: JSON for contracts and APIs; JSONL for events; Markdown for skills/instructions; TOML candidate for human configuration; RDF/Turtle for ontology exchange; Bash for executable procedures; TOON for selected model-facing contexts. Measure TOON token and comprehension effects per model; retain lossless machine interchange.

## 6. Research baseline and implications

These are literature leads from the prior investigation, not a systematic review. Verify bibliographic metadata, full methodology and applicability before citing in a publication. No paper-specific numerical claim is promoted to a design guarantee.

| Work | Implication |
|---|---|
| [Towards a Science of Scaling Agent Systems](https://research.google/blog/towards-a-science-of-scaling-agent-systems-when-and-why-agent-systems-work/) | Coordination can improve or harm task performance. The prior notes report +81% for Finance-Agent and −70% for PlanCraft; verify precise baseline and measure before reuse. |
| [Agentless](https://arxiv.org/abs/2407.01489) | Localization, repair and validation can outperform unnecessarily complex autonomous flows; retain simple execution. |
| [SWE-agent](https://arxiv.org/abs/2405.15793) | Agent-computer interfaces matter; design CLI outputs and tools for agents, not only humans. |
| [Building Effective Agents](https://www.anthropic.com/research/building-effective-agents) | Distinguish deterministic workflows from autonomous reasoning; route, parallelize, delegate and evaluate when justified. |
| [ACON](https://proceedings.mlr.press/v306/kang26b.html) | Context compression is a candidate for long-horizon tasks; prior notes report 26–54% peak-memory token reduction, not independently reproduced here. |
| [Effective Strategies for Asynchronous Software Engineering Agents](https://arxiv.org/abs/2603.21489) | Literature lead: isolated workspaces, dependency planning and checked integration. |
| [When Agents Coordinate](https://arxiv.org/abs/2608.16801) | Literature lead: quantify coordination overhead and gains. |
| [AsynCodeBench](https://arxiv.org/abs/2609.32662) | Literature lead: test cross-agent dependencies. |

The final three references are carried forward from earlier research notes and have not been independently reopened in this consolidation. Treat as unverified leads, not established findings. Candidate comparisons: [Overstory](https://github.com/jayminwest/overstory), [AgentBridge](https://github.com/yoonjae26/AgentBridge); inspect source, licensing, actual capabilities and tests before adoption.

## 7. Durable execution and collaboration

References: [Temporal](https://github.com/temporalio/temporal), [Restate](https://github.com/restatedev/restate), [DBOS Go](https://github.com/dbos-inc/dbos-transact-golang), [Watermill](https://github.com/ThreeDotsLabs/watermill), [Durable Execution for Agents](https://martinfowler.com/articles/durable-execution-agents.html).

Candidates: transactional mission state, append-only event history, checkpoints for completed operations, explicit attempt identities, reconciliation of external effects. Durable execution is not exactly-once execution. A crash after an external effect but before recording success creates an ambiguous state; inspect external state, use idempotency where available, escalate if uncertain. Persist plan/contract versions and artifact identities. Resume without rebuilding context or repeating completed work indiscriminately.

Collaboration: model task dependencies, artifact contracts, resource conflicts, lane ownership, budgets and integration order. Example: specification → API contract → parallel frontend/backend → integration tests → release gate. Parallelism only for independent work; otherwise sequence. A dependency becomes satisfied only after its declared output is verified. Worktree alone is not isolation. Do not build distributed scheduling before proving local coordination.

## 8. Policy engineering

Decision point evaluates actor, action, resource, context and approval; enforcement point mediates actual action. Allow, deny or require approval. Record decision and result. Candidates: [CEL-Go](https://github.com/cel-expr/cel-go) for bounded expressions, [Cedar-Go](https://github.com/cedar-policy/cedar-go) for authorization, [OPA](https://github.com/open-policy-agent/opa) for richer policies, [Landlock](https://landlock.io/) and [Bubblewrap](https://github.com/containers/bubblewrap) for Linux restrictions. Evaluate separately; no need to integrate all of them.

Implementer: repository read, scoped workspace write, tests; reviewer: read-only source and independent test environment; publication and production require explicit delegated authority. Prevent self-granted permission, cross-mission secret access, silent contract modification and self-approval where independent verification is mandated. Fail closed on mandatory enforcement; passive observability can degrade gracefully. Untrusted repo content, agent output and web pages are data, not authority.

## 9. Context and knowledge engineering

Context compiler candidate: resolve task needs; retrieve project/engineer profile, mission state, code graph, skills, standards and past evidence; rank; deduplicate; compress; validate freshness/consistency; render to Markdown/JSON/TOON; track source and budget. Mandatory policies/criteria cannot be lost during compression. Context provenance, source revisions and access control matter. Retrieve on demand, avoid reloading everything. Integration with 7prompt optional, not required.

Distinguish domain model (runtime objects), ontology (formal concepts and semantic relationships), knowledge graph (instances). MISHKAN ontology and TTL are starting references: [ontology](https://github.com/Y4NN777/7claude-cfg/blob/main/docs/design/MISHKAN_ontology.md), [TTL](https://github.com/Y4NN777/7claude-cfg/blob/main/payload/mishkan/ontology.ttl). Preserve agent/team/project/sprint/task/decision/research/case/resource/incident/ADR/runbook/security finding concepts and governed promotion; correct mismatches between schema and usage.

Six conceptual views, not six databases: Engineering (requirements/risks/components), Code (symbols/dependencies), Execution (missions/runs/events), Agent (capabilities/tools/permissions), Knowledge (concepts/sources/experiences), Evidence (claims/tests/results). Investigate a typed Go operational model with RDF projections rather than making RDF a required runtime dependency. PROV-O maps entities, activities and agents; SHACL can validate graph constraints. Retain explicit identities, cardinality, provenance, timestamps and versioning.

## 10. Goal-oriented execution and evidence

Four candidate strategies: direct agent, deterministic workflow, orchestrator-workers, bounded evaluator-optimizer. Choose the simplest sufficient approach based on risk, dependencies, separability, verifiability and budget. This routing policy itself needs evaluation. A completed procedure is not proof of goal satisfaction.

Termination reasons: SUCCEEDED, BUDGET_EXHAUSTED, ITERATION_LIMIT, STALLED, WAITING_APPROVAL, BLOCKED, FAILED, CANCELLED. Some are waiting/blocked states, not terminal outcomes; distinguish in the runtime state machine. Detect lack of progress with explicit measurable signals, not subjective agent confidence alone.

Proposed evidence taxonomy (not a standard): E0 claim; E1 artifact; E2 observed execution; E3 relevant verification; E4 independent verification; E5 signed revision-bound attestation. Signing does not establish semantic correctness and levels are not universally cumulative. Preserve negative evidence and skipped checks; link requirement → task → run → artifact revision → verification run → evidence → claim. Record verifier identity, exit status, inputs, tool version and digest. Exact commit/tree and relevant environment matter.

## 11. Technology candidates and adoption sequence

| Priority | Candidate | Validation before commitment |
|---|---|---|
| P0 | Go stdlib, Bash, Git CLI | Build, process lifecycle, platform support |
| P0 | SQLite, JSON/JSONL/Markdown, JSON Schema | Driver, durability settings, migration, validation |
| P0 | Claude Code and Codex CLI adapters | Actual installed-version flags, events, cancellation, permissions, resume |
| P0 | Go testing, shell checks | Unit, integration, crash and policy tests |
| P1 | CEL-Go | Is simple typed policy insufficient? |
| P1 | ACP, MCP Go SDK | Capability negotiation and conformance |
| P1 | chromedp or Rod | Persistent browser state, QA snapshots, resource costs |
| P1 | OpenTelemetry, Bubble Tea | Need for export and TUI demonstrated |
| P2 | PROV-O, RDF/Turtle, SHACL; graph storage | Query and interoperability needs, storage tradeoffs |

Other leads: Cobra vs standard flag; errgroup; Unix sockets/net/http; Tree-sitter, LSP, SCIP; text/template; in-toto; ShellCheck and Bats. No mandatory Node/Bun/Python for the core; external agent runtimes or graph/browser services may bring their own dependencies. No mandatory Redis, Kafka, Kubernetes or microservices.

## 12. Experimental program

Run comparable tasks with same host/model/version, initial repo, budget and acceptance tests; repeat trials; record failures and uncertainty; separate deterministic measurements from model judgments. Use independent calibrated judges where needed. Prefer task suites across repositories rather than home-field tests only. No results are claimed for our product.

| Hypothesis | Comparison / measures |
|---|---|
| Skills help | Baseline vs skill; functional success, cost |
| Panels help | Single review vs independent lenses vs multi-model; recall, precision, cost |
| Contracts reduce omissions | Unenforced vs enforced; obligation coverage, false blocks |
| Decision gates reduce friction | Sequential vs grouped; interactions, incorrect approvals |
| Graph retrieval helps | Raw retrieval vs graph-assisted; tokens, accuracy, staleness |
| Memory helps continuity | Restart with/without durable context; repeated work, success |
| Routing helps | Fixed vs adaptive; quality, cost, latency |
| Policies prevent unauthorized action | Controlled adversarial fixtures; allowed/blocked, false decisions |
| Workflows help delivery | Direct agent vs orchestration; tests, regressions, time, cost |
| Durable execution works | Fault injection between transitions/external effects; duplicate effects, recovered state |
| Coordination helps | Sequential vs parallel; conflict rate, integration correctness, overhead |
| TOON helps | JSON vs TOON by tokenizer and task; fidelity, tokens, success |

[gstack-evals](https://github.com/garrytan/gstack-evals) is a valuable example of publishing wins and losses. README reports November 2026 review-panel gains with higher costs, home-field and reliability caveats, and removal of skills that fail evaluations. Do not extrapolate those results. Benchmark limitations (including SWE-bench Verified contamination/saturation concerns) motivate project-specific fixtures; verify literature before publication.

## 13. Open investigation ledger

- Pin repository commits and produce file-level inventory with source references and license/NOTICE review.
- Inspect remaining crew/captain, generated skill pipeline, host renderers, contracts, state and evaluation implementation in full.
- Inspect MISHKAN actual ontology, Graphify integration, Cognee contracts and observability implementation, not only design docs.
- Verify literature leads and standards versions; run dependency and security review.
- Prototype process supervision, sandbox and crash reconciliation; compare storage and host adapters.
- Establish evaluation corpus and baseline before porting large catalogs.

**Handoff:** sufficient material for product identity and requirements discussion, not for final architecture approval. See [PRD](01-PRD.md), [SRS](02-SRS.md), [System Design](03-System-Design.md) and [Software Architecture](04-Software-Architecture.md).
