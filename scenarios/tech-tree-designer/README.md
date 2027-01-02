# Atlas

Atlas is Vrooli’s workspace for understanding and designing software ecosystems. Its scenario and command name remain `tech-tree-designer`.

**Plan** opens an editable map. **Connect** compares intent with potential providers. **Systems** lets you move between repository observations and proposed releases. Capture an unfinished thought from any view. Identify its assumptions, collect conflicting evidence and record what you decide and what happened.

## What You Get

Open **Atlas direction** in Worlds to read why this product exists, which questions remain open and what would change the plan. Use **Learning systems** for worked examples and **Repository ontology** to begin with an existing hierarchy. The scale study contains generated entries. It exercises rendering and search.

## Start locally

```sh
vrooli scenario start tech-tree-designer
vrooli scenario wait tech-tree-designer
tech-tree-designer world list
tech-tree-designer graph systems --json
tech-tree-designer assess release --json
```

Use the UI address returned by the scenario lifecycle. The initial Learning systems world contains 100 authored app ideas and illustrative economics. The Repository ontology world preserves a snapshot of the existing capability data. Open Worlds to fork either, take a fresh ontology snapshot, or start empty. Each save creates a revision on this installation. The browser stores display preferences and saved locations.

## Documentation Map

[First session](docs/QUICKSTART.md) · [Development entry](docs/START-HERE.md) · [Interaction design](DESIGN.md) · [Product requirements](PRD.md) · [API](docs/reference/api-endpoints.md) · [CLI](docs/reference/cli-commands.md)

## What the evidence means

- A manifest declares a dependency. The analyzer records a more limited set of observed imports. Neither proves runtime behavior.
- A proposed link can become an accepted responsibility. A test of that responsibility has its own scope, environment and revision.
- A path comparison is conditional on the shortlist and assumptions. The solver can prefer holding the budget. The formal checks cover specified mathematical claims.
- Local decisions, document proposals and publication are separate operations. Review the exact diff and inspect each receipt before retrying an interrupted operation. Never infer release approval from a passing calculation.

See [verification](docs/internal/TESTING.md) and [known limits](docs/internal/PROBLEMS.md) before using a result for a release decision.

## Customize Safely

Fork a named revision in Worlds. Review any outside content before importing it. For an independent direction start empty. Use Settings for personal display preferences. For changes to the repository, use [revision-bound review](docs/reference/REVIEW.md). Read [the path model](docs/guides/STRATEGY.md) before interpreting financial numbers.
