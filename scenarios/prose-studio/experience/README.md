# Prose Studio experience contract

[The index](index.json) maps browser paths to tasks. A library item has a stable project and piece ID. The editor opens a view on that piece. Feedback and delivery links must keep their original version. A proposal, a personal final read and an owner verdict have different effects.

| Entry | Where the writer goes next |
| --- | --- |
| [Library](pages/library.json) and [New](pages/intake.json) | Find current writing, include older versions or open a private draft. |
| [Project](pages/project.json) and [Manuscript](pages/editor.json) | Arrange chapters, write, compare changes, read and prepare an export. |
| [Review link](pages/review-link.json) | Follow a bound delivery, open Needs review or recover the original ledger. |
| [Training](pages/training.json) | Review sample permissions and held-out membership before configuring a run. |
| [Settings](pages/settings.json) | Manage defaults, confirm service availability and restore independent copies. |
| [Writing tools](pages/dashboard.json) | Open classic variation, style, document and declaration tools. |

The [journeys](journeys/) describe decisions and expected outcomes. They include steps that need real records, a failed request or an explicit human choice. The read-only [browser cases](../bas/) cover public entry routes. A visible heading alone cannot prove recovery, permission, model quality or a successful charge.

## Verify changes

Run these from the scenario directory.

```sh
experience-manager spec list prose-studio --check --json
python3 -m unittest scripts/test_experience_contract.py
(cd ui && pnpm selector:manifest && pnpm exec vitest run src/app/experience.test.tsx)
test-genie registry build
workflow-health validate scenario prose-studio --json
```

For browser verification, build the default V5 client and exercise the declared entry states on disposable SQLite storage. The script creates a project in the isolated workspace, resolves its IDs and checks visible elements in both desktop and mobile layouts. Set `CHROMIUM_BIN` if Playwright cannot find Chromium.

```sh
(cd ui && pnpm build)
python3 scripts/check_studio.py ui/dist /tmp/prose-experience --experience
```

Source validation has no live capture. Use `experience-manager spec validate prose-studio --json` only with active capture admission. Review any missing evidence separately. The [studio guide](../docs/guides/studio-v5.md) describes the wider acceptance checks.

## Saved records, workflows and stale links

State setup can only navigate to a route or query. States that need mutable data or an interaction therefore keep a `manual` claim with a rationale that links an executed browser check. The same `check_studio.py --experience` run also exercises those states against disposable SQLite data:

| Claim group | Executed browser check |
| --- | --- |
| Empty library heading and new entry | `check_experience.py::verify_empty_library` |
| Classic review delivered copy | `check_experience.py::verify_classic_review_delivery` |
| Declaration validation retry | `check_experience.py::verify_declaration_retry` |
| Editor manuscript, reading, intent, comparison and proof | `check_experience.py::verify_editor_states`, `check_editor.py::new_brief`, `check_editor.py::review`, `check_studio.py::journey` |
| Editor concurrent-save conflict | `check_experience.py::verify_editor_conflict` |
| Project title and stale update refresh | `check_experience.py::verify_project_states`, `check_experience.py::verify_project_stale` |
| Empty training heading and set tabs | `check_experience.py::verify_empty_training`, `check_experience.py::verify_training_tabs` |
| Compact navigation menu and settings switch | `check_experience.py::verify_compact_views` at mobile and 834px tablet widths |
| Variation candidate comparison | `check_experience.py::verify_variation_candidate` |

`test_experience_contract.py` verifies that no private fixture route, query flag or invented selector remains, that machine claims only target deterministic setups and supported capture viewports, and that every workflow claim links a real function in the executable checks.

The read-only browser workflows for the project and editor open links with an unavailable record ID. The default capture can verify recovery without reading a writer’s manuscript. The isolated browser check creates a real project and piece for the separate `open` states, including the title and editable manuscript, then checks the other editing views. Keep both paths when changing routes. A missing-link check alone cannot establish that a saved draft opens.

Use registered test IDs for claims that run in the accessibility capture. Claims that need a browser workflow may bind an existing browser selector and must link the executed check that proves them.
