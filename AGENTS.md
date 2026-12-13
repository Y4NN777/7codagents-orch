# Engineering instructions — 7codagents-orch

Apply [ETF](https://github.com/MF-Open-Space/ETF) as iterative engineering activities: Frame, Design, Build, Verify. Do not reopen the established product direction or turn ETF into ceremonial approval gates.

## Read before changing behavior

- `docs/01-PRD.md`: problem, product boundaries, actors and outcomes.
- `docs/02-SRS.md`: FR IDs, quality requirements, business rules and verification expectations.
- `docs/03-System-Design.md`: domain, responsibilities, invariants and interactions.
- `docs/04-Software-Architecture.md`: ports, persistence, protocols, technology candidates and increments.
- `docs/00-Engineering-Investigation.md`: upstream evidence, alternatives and open research. Verify sources before reusing code or citing scientific claims.

Load relevant sections on demand; do not copy all documents into every prompt. Treat research observations, requirements, proposed designs and demonstrated results as distinct. If documents conflict, surface the conflict and resolve against the accepted intent and evidence; update affected documents.

## Work protocol

1. Identify the requested behavior, requirement IDs, dependencies, constraints and acceptance checks. Inspect existing repository state and tests first.
2. Choose the simplest sufficient execution strategy. For consequential technical uncertainties, compare alternatives or run a bounded experiment; record the rationale. Ask the engineer only for consequential scope, authority or unresolved business decisions.
3. Implement a reviewable behavioral increment in Go and pure Bash. Prefer standard library; add dependencies only for justified needs. Keep scripts small, quote arguments, avoid untrusted eval. Use Markdown and versioned structured contracts for instructions and data. Do not scaffold unused modules.
4. Verify normal and exceptional behavior with independent checks where required. Use fake hosts and disposable fixture repositories before paid real-host calls. Do not run untrusted code with production credentials. Worktrees are not sandboxes; mandatory enforcement must be demonstrated or fail closed.
5. Record actual commands, revision, observed results, failed/skipped checks, risks and limits. Do not claim success from a model assertion, exit code or missing evidence. Reconcile unknown external effects before retry. Preserve traces without leaking secrets. Disclose material AI assistance as described in `AI_USAGE.md`; AI output is not evidence.
6. Keep changes coherent and reversible; respect scoped assignments. Do not push, merge, publish, deploy or alter external resources without appropriate authority. Preserve upstream copyright and notices; resolve licensing before copying code. Update the relevant specification when implementation reveals a consequential deviation.

## Start here

Start with increment B (managed feature mission) and the minimal safety, recovery and evidence needed to validate it. Use the technical dependency sequence in Software Architecture. A fake host should establish deterministic behavior before one real host and then the second. Compare with direct agent execution under matched conditions; one smoke run does not establish general improvement. Later increments retain the full capability vision. No tests or implementation are asserted by this documentation package.
