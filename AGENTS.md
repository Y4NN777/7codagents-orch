# Engineering instructions — 7codagents-orch

Apply [ETF](https://github.com/MF-Open-Space/ETF) as iterative engineering activities: Frame, Design, Build, Verify. Do not reopen the established product direction or turn ETF into ceremonial approval gates.

## Read before changing behavior

- `docs/01-PRD.md`: problem, product boundaries, actors and outcomes.
- `docs/02-SRS.md`: FR and SK IDs, quality requirements, business rules and verification expectations.
- `docs/SYSTEM_DESIGN.md`: domain, responsibilities, invariants and interactions.
- `docs/ARCHITECTURE.md`: ports, persistence, protocols, technology candidates and increments.
- `docs/socle.md`: accepted and open architecture decisions and current implementation status.
- `docs/00-Engineering-Investigation.md`: historical research, not normative product design. Verify sources before reusing code or citing scientific claims.

Load relevant sections on demand; do not copy all documents into every prompt. Treat research observations, requirements, proposed designs and demonstrated results as distinct. If documents conflict, surface the conflict and resolve against the accepted intent and evidence; update affected documents.

## Work protocol

1. Identify the requested behavior, requirement IDs, dependencies, constraints and acceptance checks. Inspect existing repository state and tests first.
2. Choose the simplest sufficient execution strategy. For consequential technical uncertainties, compare alternatives or run a bounded experiment; record the rationale. Ask the engineer only for consequential scope, authority or unresolved business decisions.
3. Implement a reviewable behavioral increment in Go and pure Bash. Prefer standard library; add dependencies only for justified needs. Keep scripts small, quote arguments, avoid untrusted eval. Use Markdown and versioned structured contracts for instructions and data. Do not scaffold unused modules.
4. Verify normal and exceptional behavior with independent checks where required. Use fake hosts and disposable fixture repositories before paid real-host calls. Do not run untrusted code with production credentials. Worktrees are not sandboxes; mandatory enforcement must be demonstrated or fail closed. Use `scripts/check.sh` as the common verification entry point.
5. Record actual commands, revision, observed results, failed/skipped checks, risks and limits. Do not claim success from a model assertion, exit code or missing evidence. Reconcile unknown external effects before retry. Preserve traces without leaking secrets. Disclose material AI assistance as described in `AI_USAGE.md`; AI output is not evidence.
6. Keep changes coherent and reversible; respect scoped assignments. Do not push, merge, publish, deploy or alter external resources without appropriate authority. Preserve upstream copyright and notices; resolve licensing before copying code. Update the relevant specification when implementation reveals a consequential deviation.

## External infrastructure

Both auxiliary agent delegation (A) and direct capability invocation (B) are required product capabilities. They work in embedded and managed modes. Keep the external provider optional and behind adapters. The first-party core remains Go and Bash; any required upstream extension is separately packaged and reviewed. Do not silently replace a direct action with a model-driven delegation. Enforce scope, budget, credentials and resource ownership in both modes. A provider response, timeout or deleted conversation is not proof of completion or termination. Preserve operation identity, correlate events and independently verify required artifacts.

## Start here

Continue the managed feature mission (increment 1 in v0.6, previously called B). Preserve P0.1/P0.2 and their verification records. P0.3 now provides trusted local fixture workspaces, supervision and crash reconciliation; read its evidence and limits before extending it. Next, P0.4 adds native host conformance. Run bounded A and B integration spikes in disposable environments before committing to a provider bridge; do not block unrelated native work. Keep deterministic fake-host and fixture checks before real hosts. Compare with direct agent execution under matched conditions; one smoke run does not establish general improvement. Later increments retain the full capability vision.

Use `docs/P0.3-PLAN.md` for the current behavioral slices and acceptance checks.
Keep planned work distinct from observed results in the README and foundation
record. A completed prerequisite does not establish completion of P0.3.

The README is the user entry point: explain the purpose, useful outcomes and
actual availability briefly. Keep command reference, implementation details,
test transcripts and engineering plans in their respective documents. Avoid
repeating the same status or presenting a technical walkthrough as the product
experience.

## Execution environment

Use the environment requested for the assignment. Before running checks,
inspect its toolchain, available memory, mounted paths and credential access.
Bound build/test concurrency to its resources. Install development tools
without copying production or provider credentials into worker environments.
Record the actual environment and failed setup attempts with the verification
evidence. Run the common check entry point there; a host-side check does not
substitute for a requested VM run.
