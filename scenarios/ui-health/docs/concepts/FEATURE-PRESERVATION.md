# Served feature preservation

When a feature disappears from a served page, UI Health turns the measured
difference into a version-bound Notification Hub decision. Device Control’s
[feature inventory](../../../device-control/playwright-driver/scripts/feature-inventory.mjs)
captures and compares the pages. UI Health prepares a card for review.
Notification Hub checks the card, explainer, answers and finding identity together.
Follow the [local capture guide](../../../device-control/playwright-driver/docs/local-capture.md)
to verify the browser package and rehearse capture on two loopback ports.

## Compare the same viewport

Both diff identities and both inventories must specify the same measured
`identity.viewport`, for example `390x844`. The viewport contributes to the
finding version and the Hub answer key. A desktop observation cannot close a
phone finding, even on the same route. Both keep and drop require a follow-up
inventory at the original size.

The version also binds the route, feature kind, served identity and interaction
state. Leave older findings without this binding open. Regenerate the card from
the original measured inventories and obtain a decision for its new key.
Do not guess a viewport or copy a previous answer.

## Build a card set

Run the already-installed pinned Knip scanner against the same scenario UI source build, then
run `prepare-feature-decision-cards.py` with that report, the matching Device Control diff, and the before
and after inventories. The tool refuses a build pair unless both inventories match the
measured scenario and SHA-256 build identities. It verifies every card feature was present
before and absent after, and it requires both a before-feature image and an after-screen
image. The changed inventory must include a screenshot reference on the exact
route. For a nested feature it must also show the same interaction path or
control state. An unobserved interaction on that route blocks the comparison.
Gaps on other routes do not. A feature with the same served identity under
a new ID needs reconciliation before review. These checks inspect inventory
metadata and cannot authenticate the contents of the screenshots.

```sh
cd scenarios/notification-hub/ui
../../../packages/ux-feature-audit-tools/node_modules/.bin/knip \
  --reporter json --no-exit-code --no-progress > /tmp/notification-hub-knip.json
cd ../../..

python3 scenarios/ui-health/scripts/prepare-feature-decision-cards.py \
  --diff /path/to/diff.json \
  --before /path/to/before/inventory.json \
  --after /path/to/after/inventory.json \
  --knip /tmp/notification-hub-knip.json \
  --output /path/to/feature-decisions.json
```

The required `--knip` input may be Knip JSON reporter output or
`ui-health.knip-evidence/v1`, whose rows map an exact `feature_id` to a symbol, source file,
line and reason. Knip source matching uses exact normalized source paths and, for unused
exports, an exact symbol name. It never joins by basename alone. A Knip result strengthens
the evidence but does not recommend deleting the feature automatically.

The output is `ui-health.feature-decisions/v2`: one `research-feature-decision/v2` card per
served disappearance, plus one self-contained HTML page per card in the sibling
`feature-decisions-pages/` directory, plus a brief that tells the owner how to apply and
prove either answer. The page carries the same card ID, feature ID, finding version, and
build pair as its JSON model; its two buttons prefill the Hub's keep/drop answer.
Each card subject key binds the answer to that finding and version. The producer
can pass one generated `ID.json` to `notification-hub conversations ask --feature-card`.
That command attaches the card JSON, shows the sibling `ID.html` page, creates matching
keep/drop options, attaches the sibling `ID.BRIEF.md` as the execution packet, and carries the
finding identity in the Hub resolution event. Run it with `--dry-run` to inspect the packet
first. The Hub packet check advises if the model or rendered page is incomplete or disagrees.

The rendered images together are capped at 1.35 MB before base64 expansion to fit within the
Hub's 2 MiB explainer limit. The tool writes card data locally; do not commit inventories,
screenshots, or knip output that contains private source details.

## Close a decision

The Hub's resolved event echoes the card's derived subject key with the answer. Join that key
to the card record to recover its ID, feature ID, finding version and before/after build
identities. Then run `record-feature-disposition.py` with the card, resolution event and a
later `bas-feature-inventory/v1` bundle. For a keep decision, a feature observed directly by Device Control
can establish restoration even when other screens remain unobserved. Its ID, route,
kind and identity must match the card's served feature and its screenshot reference
must be present. The disposition records that reference for review. The command checks
the inventory metadata only. Inspect the referenced image before accepting visual fidelity.

The inventory producer records observed rows and unobserved interactions. It does
not emit a blanket completeness assertion. A missing feature in that output cannot
prove deletion. Absence requires explicit `coverage.complete: true` and the exact
finding route in `coverage.routes`. The same route and interaction checks apply
to absence claims. Even a complete inventory must show the restored feature
with its original interaction state and screenshot reference for a keep.
The command rejects duplicate feature IDs and duplicate served identities. Leave the decision open when
evidence is missing.

For a drop, pass a `ui-health.feature-deletion-proof/v1` record containing the same card ID,
feature ID, finding version and source path, `status: "deleted"`, a commit ID and at least one
removed symbol. This is a reviewable owner attestation, not Git verification: the tool checks
its binding to the card but does not fetch the commit or inspect the repository. Preserve the
proof record with the disposition and independently inspect the source change before treating
the closure as accepted.

```json
{
  "schema": "ui-health.feature-deletion-proof/v1",
  "card_id": "LOSS_1",
  "feature_id": "nav-settings",
  "finding_version": "sha256:<64 lowercase hex digits>",
  "source": "ui/src/Nav.tsx",
  "status": "deleted",
  "commit": "<40 or 64 lowercase hex digits>",
  "removed_symbols": ["SettingsNav"]
}
```

The tool creates cards for losses in the supplied diff. It cannot crawl pages,
run Knip, claim capture completeness, or independently verify owner-provided source-removal
proof. Device Control capture authorization, inventory coverage and source-to-served attestation remain
separate inputs.
