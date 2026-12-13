# 7codagents-orch — Product Requirements Document

**ETF baseline · Revision 0.3 · 2026-12-13**

ETF Frame. Product direction established; adoption priorities and measurable improvement targets remain hypotheses until evaluated. Read the [investigation](00-Engineering-Investigation.md) for source evidence and the [SRS](02-SRS.md) for normative behavior.

## 1. Decision register

| ID | Decision | Status |
|---|---|---|
| D01 | Working project identity: 7codagents-orch | User-provided working name; canonical GitHub repository is Y4NN777/7codagents-orch (v0.3 package previously used 7software-agent-orch) |
| D02 | Go and pure Bash as primary implementation languages | User-stated direction |
| D03 | Draw from the useful capabilities and philosophies of MISHKAN and gstack | User-stated direction |
| D04 | ETF documentation: research plus PRD, SRS, System Design and Software Architecture | Supersedes the prior two-document layout at owner request |
| D05 | Host-independent, local-first programmable orchestration | Accepted direction; implementation details subject to validation |
| D06 | Embedded and managed operating modes | Accepted direction; implementation details subject to validation |
| D07 | Composition of capabilities rather than mandatory fixed organization | Accepted direction; implementation details subject to validation |
| D08 | Modular Go core, Git CLI, SQLite, local process execution | Accepted direction; implementation details subject to validation |
| D09 | Claude Code and Codex first; ACP/MCP adoption sequence | Accepted direction; implementation details subject to validation |
| D10 | Independent verification, revision-bound evidence and scoped human authority | Accepted direction; implementation details subject to validation |
| D11 | Formal ontology with typed runtime model and RDF projection | Accepted direction; implementation details subject to validation |
| D12 | Initial feature implementation POC and comparative benchmark | Accepted direction; implementation details subject to validation |

The owner explicitly agreed to proceed directly with detailed design after reviewing the consolidated product direction. No further general product approval gate is required. Technical choices that need evidence remain provisional. The POC is the first implementation slice, not a reduction of the product vision.

## 2. Product identity

**Product positioning:** A programmable software engineering orchestration system that combines specialized agent capabilities, deterministic execution, persistent engineering knowledge and evidence-driven verification.

Problem: existing coding agents can reason and perform work, but reliable end-to-end engineering involves explicit objectives, constraints, context, collaboration, verification, durable state and human decisions. Repeated prompts and blanket multi-agent teams can increase friction, cost and unpredictability. The product should make these engineering concerns programmable and observable without requiring a new model or replacing an existing coding agent.

Users: individual engineers, maintainers, small engineering teams and operators of software factories. Individual local use is the first proposed deployment context, not an exclusion of teams.

### Engineering principles

1. Engineering over prompting: software-enforced invariants where feasible.
2. Goals over steps: success follows verified acceptance, not activity count.
3. Evidence over claims: preserve positive, negative and missing evidence.
4. Simplicity before autonomy: use the simplest sufficient execution strategy.
5. Capabilities over personas: roles are composable; named organization is optional.
6. Deterministic control, adaptive reasoning: separate constraints from model decisions.
7. Separation of production and verification: independent checks when required by risk.
8. Context with provenance: relevant, fresh, scoped and traceable.
9. Human authority by design: explicit approval and delegation.
10. Measured evolution: evaluate gains, overhead and failure; remove ineffective augmentation.
11. Open standards first: native interoperability without lowest-common-denominator guarantees.
12. Local-first, composable and programmable: inspectable interfaces, no imposed external control plane.

## 3. Scope and boundaries

Four product foundations: orchestration intelligence (routing, coordination and durable execution); context intelligence (knowledge and context compilation); engineering assurance (contracts, policy, tests and evidence); engineering intelligence (observation, experiments and improvement).

Full capability catalogue to study: product and requirements engineering; system design; research; design/UX; implementation/refactoring; quality and browser QA; security; platform engineering; release and documentation; knowledge; agent engineering; observability/evaluation; governance. These are capability domains, not mandatory teams or services.

Non-goals: building an LLM, replacing Claude Code/Codex, general-purpose assistant, mandatory 45-agent hierarchy, literal upstream feature parity, custom browser engine, mandatory graph server or new proprietary protocol. Distributed scheduling and authorized production delivery are deferred beyond the first slice, not excluded from the long-term product. All useful upstream capabilities remain candidates for measured migration. Later integrations with 7prompt (context), YAKACH (evidence/evaluation), Kio (session/workspace infrastructure) and Software Factory are optional; no dependencies assumed. Define boundaries before sharing components.

## 4. Actors and use cases

| Actor | Responsibility |
|---|---|
| Engineer / owner | Express intent, constraints, approve scope and sensitive actions, accept outcomes |
| Orchestrator | Maintain state, dispatch, route, enforce transitions and aggregate results |
| Implementer | Produce scoped artifacts under assigned permissions |
| Reviewer / verifier | Independently evaluate claims and artifacts when policy requires |
| Researcher / specialist | Resolve uncertainty or contribute domain expertise |
| Host adapter | Translate execution, events and supported controls |
| External systems | Git, test runner, browser, MCP tools, knowledge sources, issue tracker |

| Use case | Priority candidate | Outcome |
|---|---|---|
| UC01 Direct scoped change | P0 | Verified result without unnecessary workflow overhead |
| UC02 Feature implementation and verification | P0 | Mission with isolated workspace, tests, independent review and evidence |
| UC03 Interrupt/resume | P0 | Reconciled state, no silent replay of effects |
| UC04 Human decision gate | P0 | Grouped, revision-bound decisions; resume after approval |
| UC05 Parallel feature lanes | P1 | Dependency-aware coordination and safe integration |
| UC06 Architecture and research panel | P1 | Alternatives, sources, tradeoffs, explicit uncertainty |
| UC07 Browser QA and release | P1 | User-flow tests and exact-revision readiness |
| UC08 Context and knowledge retrieval | P1 | Task-specific context and governed learning |
| UC09 Capability evaluation | P0 baseline / P1 expansion | Measured comparison with unaugmented agents |
| UC10 Embedded skill installation | P1 | Native host experience with transparent capability limits |

## Product outcomes and validation

| Outcome | Observable measure | Validation approach |
|---|---|---|
| Less repeated coordination | Human interventions and repeated context tokens | Matched tasks, direct vs augmented agent |
| Reliable delivery | Acceptance success, regressions, missing checks | Frozen fixtures and independent verification |
| Continuity | Lost work, repeated operations, recovery success | Interrupted missions and restart experiments |
| Controlled collaboration | Conflicts, unauthorized writes, integration failures | Dependency and scope scenarios |
| Useful engineering knowledge | Retrieval relevance, freshness, cost | Graph/context ablations |

No numeric improvement target is confirmed. Record baselines before setting targets. Product completeness covers the capability families below; a POC is not the product boundary.

### 17.7 Capability migration catalogue

Preserve upstream useful functionality through a living mapping, not a literal port. Each entry records upstream path/version, capability, prerequisites, implementation mechanism, expected evidence, license notice, tests and migration disposition. Initial groups:

| Capability family | Source examples | Implementation direction |
|---|---|---|
| Engineering organization | MISHKAN profiles, roles, standards | Configurable profiles and on-demand roles |
| Research | MISHKAN research pipeline, gstack office-hours | Evidence-aware research skill and bounded workflow |
| Planning and design | gstack autoplan, design skills; MISHKAN architecture panel | Risk-based planning, decision gates, review contracts |
| Implementation | MISHKAN team workflows, gstack lanes | Direct execution, scoped assignments, dependency DAG |
| Review and QA | gstack review/qa, MISHKAN QA | Independent verification, browser adapter, targeted panels |
| Security | Both projects' hooks and gates | Typed policy, native enforcement, detectors |
| Delivery | gstack ship, receipts, merge queue; MISHKAN readiness | Revision-bound readiness; controlled integration later |
| Knowledge | MISHKAN Cognee/Graphify and ontology | Pluggable retrieval, formal semantic model, governed promotion |
| Observability and evaluation | Both projects; gstack-evals | Normalized events, matched experiments, improvement proposals |
| Installation and host support | gstack renderers, MISHKAN installer | Portable skills, host adapters, ownership ledger |

Full migration inventory remains an engineering deliverable: do not equate this grouping with a file-by-file audit. Preserve license and notices when copying; clean reimplementation of ideas remains possible. Own project license is unresolved pending review.

