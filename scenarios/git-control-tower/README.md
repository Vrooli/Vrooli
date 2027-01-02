# Rigel (git-control-tower scenario)

Agents use `prompt-manager skill read git-control-tower` for immutable capture,
collection, diff, and wait decisions. Reliability regulation uses
`prompt-manager skill read git-control-tower-improve`.

Agent-friendly git repository control plane: a REST/Connect API, CLI, and web UI for structured git operations and change review.

## What This Scenario Provides
- **Git advisory and human-control API + CLI**: status, diff, history, blame, content search, and explicit operator controls — structured for bounded invocation (`git-control-tower --help`). Agents may read and draft; stage/unstage, commit, branch/worktree, discard, push, pull, and merge actions require verified human intent.
- **Web UI**: Changes tab (optimistic staging, commit panel), diff viewer, history/blame, branch selector, file search.
- **Commit messages**: separate title and description fields, evidence collection for up to 32,768 staged files, disclosed reusable suggestions, and an explicitly started drafting agent with bounded representative context. See [advisory operations](docs/operations/ADVISORY-OPERATIONS.md#staged-commit-messages).
- **Baselines**: the primary review primitive — see below.
- **Scenario review panel**: readiness reviews per scenario (`git-control-tower review {run,summary,status}`) running test-genie phases plus standards/tidiness/auditor dimensions.
- **Managed pre-commit hook**: configurable hook kinds (none/gct/user/framework) running exactly one command (default `vrooli hygiene`), with one-shot skip.
- **Sandbox attribution**: changed files from sandbox runs carry their run, owner, timestamp, and line totals in the Changes surface; selection remains the operator's review gesture.
- **Credentials**: git credential/SSH resolution for fetch/push operations.

Host-neutral advisory drafts, provenance, trailer resolution, and constrained review are implemented as the maturity work advances. Provider authentication and host mutation remain owned by Integration Hub, and live publication remains a separate human acceptance gate.

For human CLI mutations, the branch commands and repository staging, untracking, commit and recovery-preparation commands display a preview. To acknowledge it, repeat the same command and append the printed `--confirm-preview=TOKEN`. The acknowledgement covers the arguments, repository, operation and reviewed revision. The server verifies human authority and issues the one-time intent. The existing explicit `repo commit --yes` option still requires server-verified human authority.

## Baselines — the primary review primitive

A **baseline** anchors one comprehensive Test Genie run at a point in time so
you can answer *"did my change
cause this failure, or was it already failing?"* without touching the working
tree — the regression-diagnosis replacement for `git stash`.

- **UI**: the **Baselines tab** captures, compares, and deletes immutable run
  anchors. Review panels render Test Genie's dynamic phase diffs and select
  typed evidence such as workflow videos by artifact kind.
- **CLI** (agent surface): see the canonical [baseline command reference](docs/reference/cli-commands.md#baseline--one-run-review-baselines-replaces-git-stash-for-diagnosis), including durable collections and engagement lifecycle commands.

A baseline owns no artifacts. Test Genie owns the anchored run, descriptors,
comparison semantics, evidence catalog, and opaque artifact access. See
[`docs/baseline-model.md`](docs/baseline-model.md) for the architecture,
branch scoping, migration rules, and concurrent-agent safety.

## Operational Targets
See `scenarios/git-control-tower/PRD.md:1`.

## Requirements Tracking
`requirements/` mirrors the PRD’s operational targets. Add tests tagged with `[REQ:<id>]` to automatically sync status.

Useful commands:
- `vrooli scenario requirements lint-prd git-control-tower`
- `vrooli scenario requirements report git-control-tower --format markdown`
- `vrooli scenario requirements sync git-control-tower`

## Running
Use the scenario Makefile:
- `make start`
- `make stop`
- `make logs`
- `make test`

Review test summaries read Test Genie's canonical run history, including scoped native runs. An exact requested run is never replaced by a newer run. Phase counts and failed/error outcomes come from that run; a scoped passing run is evidence for its selected phases and does not certify the entire scenario. Fresh review test execution retains the canonical run ID for its follow-up read.

## Release Desk

Open **Release Desk** from the header to compare local branches. Review area evidence, organize themes and edit one text for the pull request and release notes. Handoff provides the privacy check, copy action and confirmed release-file save.
