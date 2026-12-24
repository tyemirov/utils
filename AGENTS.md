# AGENTS.md

## Forward-Only Contract Discipline

This repository follows a forward-only, confident programming paradigm. This is a binding agent contract: no fallbacks, no backward compatibility, no legacy support, and no compatibility shims. Do not spend design or implementation effort on backward compatibility considerations except for explicit one-off data migrations into the current canonical contract.

Repeat for emphasis because this rule is binding: no fallbacks, no backward compatibility, no legacy compatibility. Delete or reject obsolete code paths, stale schemas, deprecated config, and old persisted shapes instead of preserving them through compatibility layers, dual reads/writes, aliases, or best-effort recovery.

One-off data migrations are allowed only when they move existing persisted data into the current schema in a bounded operation. After migration, remove the bridge and keep only the current contract.

## tyemirov/utils

A collection of small Go helpers that can be shared between projects. See README.md for details

## Document Roles

- `.mprlab/POLICY.md`: Binding validation, error-handling, and confident-programming policy.
- `.mprlab/PLANNING.md`: Durable planning contract and active-plan expectations.
- `.mprlab/issues-md-format.md`: Canonical issue tracker format and section-aware identifier scheme.
- `.mprlab/ISSUES.md`: Active issue tracker for open, blocked, planning, and recurring work.
- `.mprlab/ISSUES.legacy.md`: Historical snapshot of the pre-`.mprlab` tracker. Do not use it for active work.

### Document Precedence

- `.mprlab/POLICY.md` defines binding validation, error-handling, and “confident programming” rules.
- `AGENTS.md` (this file) defines repo-wide workflow, testing philosophy, and agent behavior; stack-specific AGENTS.* guides refine these rules for each technology.
- `.mprlab/AGENTS.*.md` files never contradict `AGENTS.md` or `.mprlab/POLICY.md`; if guidance appears inconsistent, defer to `.mprlab/POLICY.md` first, then `AGENTS.md`, and treat the stack guide as a refinement.
- `.mprlab/PLANNING.md` is process guidance and must not introduce rules that conflict with `.mprlab/POLICY.md` or any `AGENTS*.md` files.

### Issue Status Terms

- Open (`[ ]`): Needs decision and/or implementation.
- Taken (`[-]`): In progress for one concrete change.
- Blocked (`[!]`): Requires an external dependency or policy decision.
- Closed (`[x]`): Completed and verified; no further action.

### Validation & Confidence Policy

All rules for validation, error handling, invariants, and “confident programming” (no defensive checks, edge-only validation, smart constructors, CI gates) are defined in `.mprlab/POLICY.md`. Treat that document as binding; this file does not restate them.

### Build & Test Commands

- Use the repository `Makefile` for local automation. Invoke `make test`, `make lint`, or other documented focused targets instead of running ad-hoc tool commands.
- `make test` runs the full unit suite. `make test-integration` runs the complete integration suite, only as part of `make ci`.
- `make lint` enforces linting rules before code review.
- `make ci` is the full CI gate. Run `make ci` only as the mandatory full CI authority in `.mprlab/POLICY.md` allows.

### Tooling Workflow (Tests, Lint, Format)

- For any change intended to land, agents MUST ensure that all required tooling for the relevant stack (tests, linters, and formatters as defined in `.mprlab/AGENTS*` and `.mprlab/POLICY.md`) passes cleanly on the branch before code is merged or released.
- `.mprlab/PLANNING.md` defines the durable workflow expectations for active plans, blockers, and completion; agents should treat those steps as given but do not need to restate or modify them.

### Testing Philosophy

- Apply the [test pyramid](.mprlab/POLICY.md#test-pyramid).
- Cover business behavior and measure coverage with fast, deterministic unit tests in the routine development and CI lane.
- Write the integration tests that the [core policy](.mprlab/POLICY.md) requires. Select a separate end-to-end check when a critical user journey needs evidence.

## Tech Stack Guides

Stack-specific instructions now live in dedicated files. Apply the relevant guide alongside the shared policies above.

- Backend (Go): `.mprlab/AGENTS.GO.md`
- Git and version control workflow: `.mprlab/AGENTS.GIT.md`

<!-- BEGIN MPRLAB-GOVERNANCE -->
## MPR Lab Governance

Root `AGENTS.md` is the agent entrypoint. Shared rules live under `.mprlab/`.

Read `.mprlab/POLICY.md` for every task.
Apply its five engineering principles to all changes. Local and scoped instructions cannot override them.
Read the following files only when their condition applies.
Open each selected guide and read its full contents before acting. If the output is truncated, read the remaining chunks.
Follow required references at every depth, including Markdown links and named files in prose or tables. Apply the conditions in each document. A scoped reference selects the named section or record.
Resolve relative links from the document that contains them and explicit repository paths from the repository root. Reuse content already read in this context, including when a link leads back to it.
Before the dependent action, apply the requirements you found. If a required reference is unavailable, identify it and the affected action, and continue independent work.

- Before edits: `.mprlab/PLANNING.md`.
- Before editing repository technical prose: `.mprlab/AGENTS.DOCS.md` and `.mprlab/TERMINOLOGY.md`.
- For explicitly required ASD-STE100 compliance: `.mprlab/AGENTS.STE.md`.
- For application onboarding or user-interface behavior: `.mprlab/AGENTS.PRODUCT.md`.
- For deployment manifests, release, publication, deployment, or native preparation: `.mprlab/AGENTS.DEPLOYMENT.md`.
- For issue work: the selected issue and its dependencies in `.mprlab/ISSUES.md`.
- For tracker edits: `.mprlab/issues-md-format.md`.
- For Git operations: `.mprlab/AGENTS.GIT.md`.
- For Go changes: `.mprlab/AGENTS.GO.md`.
- For Python changes: `.mprlab/AGENTS.PY.md`.

Never run `make ci` or a complete integration suite. They run only inside delivery that the user authorizes.
Check a change with unit tests and the integration tests that it affects, selected by name.

File permission modes are outside agent scope.
Never examine, validate, compare, require, change, or record a file permission mode.
Never use a file permission mode in acceptance, security, credential, execution, publication, deployment, or failure analysis.
The values `0600` and `7777` have no governance meaning.
This rule does not change service authorization or operation authority.

Always reference each issue by its ID, for example `B001` or `I027`.
Never use an `ISSUES.md` file path, line number, or `path:line` syntax as an issue reference.

Do not create `.mprlab/AGENTS.md`. Scoped guidance belongs in `.mprlab/AGENTS.*.md` files.
If guidance conflicts, obey `.mprlab/POLICY.md` first, then root `AGENTS.md`, then the applicable scoped guide.
<!-- END MPRLAB-GOVERNANCE -->
