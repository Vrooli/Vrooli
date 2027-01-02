# Operator feedback ledger — Nooch redesign

## Historical feedback — superseded

This file preserves original operator words and earlier dispositions. The [delivery archive](REDESIGN_LEDGER.md#retired-delivery-records) identifies where to recover the former commission’s feedback. Preserve unresolved assigned entries verbatim with their source.

The rules and entries below document the historical convergence process.

## Rules

1. **Capture before acting.** The moment the operator says something about this
   work, append it here **verbatim** as a new entry (split distinct asks into
   separate entries), then act on it.
2. **Re-read every pass.** Read this file at the start of every build slice and
   every review pass.
3. **Resolve with a receipt.** An entry closes only with evidence: what changed,
   where, and the command output or capture that proves it. Never edit or delete
   the operator's words.
4. **Statuses:** `open` (not yet satisfied), `resolved` (satisfied, receipt
   recorded), `standing` (a rule that applies for the whole effort; verify it every
   pass and record any violation as a new open entry).
5. **The goal is not done while any entry is `open`.**

## Entries

### OF-010 — 2026-12-09 — Equipment selection and meal fit

> "For the appliances, I understand that some meals are based on appliance and it should assume I have them all if none are configured. But also the page for configuring the equipment is confusig. You're supposed to be able to click in the image to select, but the image only shows a stove, the overlay on the stove doesn't seem selectable, and in general it seems like a nice image but if it doesn't contain all appliances it's not very useful. And it lets me add appliances in one click, but for some reason removing requires an additional confirmation? That whole confirmation copmonent should not be there. There's also no indication from the equipment selection how many meals will be applicable given the selections"

- **Source:** operator correction during the active Nooch maturity goal.
- **Status:** `resolved` — the live Equipment page has the full direct-toggle catalog and no partial stove illustration. The current saved profile shows `104 meals fit · 0 need review · 3 excluded` (read-only capture `/tmp/nooch-equipment-live.png`). Focused Kitchen interaction checks passed for immediate removal, removing the final appliance back to the assume-all default, and an unconfigured profile; the focused save assertion verifies the exact returned `12 fit · 3 need review · 0 excluded` totals render after removing the last appliance. The live profile was not mutated during capture. This verifies behavior at the component and live-read levels while preserving the single-person data boundary.

### OF-011 — 2026-12-09 — Prioritize usable catalog breadth and reduce debt

> "Not sure how you've been spending your time, but things are not moving nearly as quickly enough. I suspect you are for the most part churning through changes not really making much progress overall.

Here are some messages from other chats which I think applies to you:
\"\"\"
I think you need to focus much more on debt reduction to make further progress. Most problems are solved by removing patches and making the topology more pure and idiomatic. And we are trying to make Vrooli’s understanding of its own work operational: something it can query, execute, check, and improve. There's opportunity here for significant upgrades in a way that actually makes things cleaner and more professional and more optimized. I suspect you've been mostly churning through code not really doing much. But if you do spend significant more effort on following our debt reduction strategies, I think you'll be able to not only get the rest of this goal as complete as possible, but also significantly driving down complexity and messiness and bugs and everything else along the way
\"\"\"

\"\"\"
It looks like your progress is still very slow and we STILL aren't anywhere closer to having the ux clean and professional and production-ready. In my previous message, I encouraged you to take on a debt reduction minded approach to get further. I think that helped some, but clearly not enough. You are still not being bold and ambitious enough. The ui I'm seeing still looks garbage and not very usable. It fails at very basic things like loading/async behavior and avoiding layout flicker, failing to have a consistent, clean design, hiding/reducing text (way too much text), and much more. Your debt reduction efforts do seem (from the limited time I've watched your changes come through) to be making things slightly better to work with. Like it seems like you are getting rid of some (but not nearly enough) hard-coded strings and values, adopting more rcl assets, and in general deduplicating code and making things easier to work with. But you still aren't going far enough in true debt reduction, as I still see a lot of issues. And you clearly haven't done anything to make the ui more professional and clean - not one iota. So try harder please because this is really frustrating
\"\"\"

The UI for nutrition-planner does not look garbage, but it DOES still have its issues and too much text and stuff like that. Like it could look cleaner. The bigger thing though is that it looks like you are not adding any more meals, when clearly our target is over 100. I need more meals in here because I need to use this app for real soon, and it needs to be ready. Like I want to use it TOMORROW ideally"

- **Source:** operator direction during the active Nooch maturity goal.
- **Status:** `open` — prioritize real, usable meal breadth and complete daily planning; reduce complexity while advancing user-visible outcomes. Raw source count alone does not satisfy this request: meals need evidence and must work in a complete plan-to-shop-to-cook journey.

### OF-001 — 2026-09-22 — The quality bar

> "It should focus on mature, maintainable code, and a ux that's professional, responsive, and as close to the reference images as possible"

- **Source:** the operator's request that commissioned this documentation update
  and the redesign goal.
- **Status:** `standing` — verified in every review pass through the engineering
  bar ([`REDESIGN_PLAN.md`](REDESIGN_PLAN.md) §4) and the per-surface capture
  verdicts against [`../reference/mockups/`](../reference/mockups/README.md).

### OF-002 — 2026-09-22 — Keep going until it is perfect

> "This should be the type of goal with the adversarial checks that keeps going until everything is absolutely perfect."

- **Source:** same request.
- **Status:** `standing` — implemented as the convergence protocol: done only
  after two consecutive fresh hostile passes with zero material findings
  ([`REDESIGN_PLAN.md`](REDESIGN_PLAN.md) §9).

### OF-003 — 2026-09-22 — Generate the artwork and integrate the capability

> "We have tools in this project for you to generate them now, and for you to integrate the capability properly. Not sure if you connect to image-tools or ai-gateway, but it exists"

- **Source:** the operator's answer when asked how production artwork should be
  sourced.
- **Status:** `open` — resolved when every raster asset in the curated inventory
  in [`REDESIGN_PLAN.md`](REDESIGN_PLAN.md) §7.1 exists as a reviewed,
  manifest-tracked file generated through image-tools (rows marked code-native
  SVG are drawn in code), **and** the app's own
  generation workflow (R18) runs through image-tools/ai-gateway with the
  budget, review, and fallback behaviour the specification requires. Decision
  D-029.

### OF-004 — 2026-09-22 — No Plan Manager

> "Archive it. Note that this new approach should NOT use plan-manager"

- **Source:** the operator's answer about the earlier plan
  `implement-daily-nutrition-planner-to-production-ready-r0-r1`.
- **Status:** `standing`.
- **Receipt (archive):** 2026-09-22 `plan-manager plans archive
  63ef6942-e987-4659-9a1d-6ff98b1ab038` returned `PLAN_STATUS_ARCHIVED`
  (decision D-026). Verify every pass that no plan, execution, or plan-manager
  log was created for this effort.

### OF-005 — 2026-09-22 — Working name Nooch

> "And let's brainstorm actual names for this. The business apps all have a common theme. The personal apps do not have s theme yet, and not sure if they should. Perhaps we can just pick a name like Nooch for now, since I like nutritional yeast and it sounds neat"

- **Source:** the operator, after the documentation update; confirmed by choosing
  "Nooch" when asked.
- **Status:** `standing` — the display name is Nooch (D-042). Verify every pass
  that the UI renders the configured display name (wordmark, titles,
  `service.json`) and that no new hard-coded "Daily" product label appears.

### OF-006 — 2026-09-22 — Spending cap

> "The spending cap makes sense."

- **Source:** the operator, then choosing "$15 total" when asked for the amount.
- **Status:** `standing` — hard cap of US$15 on image generation for this effort
  (D-043). Verify every pass that the ledger's running total is current and
  below the cap; generation that would exceed it waits for the operator.

### OF-007 — 2026-12-01 — Wrap the goal up soon

> "i think you can weap this goal up soon please"
>
> "i still insist you wrap it up soon"
>
> "i still insist you wrap it up soon. hurry it up"

- **Source:** the operator's follow-up during the active Nooch convergence work.
- **Status:** `open` — prioritize short, outcome-moving slices and finish promptly,
  while retaining the original completion bar in [`REDESIGN_PLAN.md`](REDESIGN_PLAN.md)
  §1 and §9. Do not claim full completion until its explicit evidence gates pass.
- **Current handling:** a current-build visual capture slice, a manual shopping
  coverage slice, a fresh unit-health run, and the operator's time-baseline
  disposition are recorded in [`PROGRESS.md`](PROGRESS.md). Remaining release
  gates are tracked as A-002, A-003, A-004, and A-006.

### OF-008 — 2026-12-03 — Single-person local app; remove workspace overengineering

> "This is 100% supposed to be a single-person local install. The privacy/workspace stuff is definitely overengineered and not aligned with our intent. I've given that feedback many times and it hasn't been applied."

- **Source:** the operator's correction to the meal, media, and privacy architecture recommendations.
- **Status:** `resolved` — the UI has no dataset selector, and normal API calls bind to one active local dataset. A recovery-only ConfigDir setting can open a verified preserved local dataset after a full backup, without adding an in-app chooser or merging histories.
- **Receipt:** `NewLocalServiceForRecovery` rejects request IDs outside the selected active ID; `LoadActiveDatasetID` validates `<ConfigDir>/active-dataset.json`; tests cover valid/invalid selection and ensure the other dataset remains inaccessible through the normal service. The full-install bundle retains SQLite, DataDir, and ConfigDir. The recovery procedure is in `docs/operations/RUNBOOK.md`; policy is in `docs/concepts/DATA.md`. Workspace-shaped wire and storage fields remain compatibility debt only and do not provide sign-in, tenant isolation, or user selection.

### OF-009 — 2026-12-08 — Live complete weekly meal and nutrition plan

> "Note that as of 10:37am, I'm not seeing any changes. You've spent several hours on this goal, and the nutration-planner I'm seeing doesn't seem to be changed at all, and still has 6 meals and no schedule or nutrition or anything. Not sure where your changes have been going, but I'd expect to see MUCH mor progress and have that progress LIVE! I want everything complete soon and ready so that I can buy groceries today. If it doesn't automatically show a full and copmlete weekly schedule with all nutration accounted for (I'm a fairly active 180lb male around 30yo, and it should base nutrition on actual configurable user data and pulling from actual studis or whatever can provide them), then the goal is not complete"

- **Source:** operator correction during the active Nooch maturity goal.
- **Status:** `open` — the installed local app must visibly provide a complete seven-day schedule and accountable nutrition based on configurable user data and credible evidence, ready to inform today's grocery shopping. Progress must be present in the live app, not only source files. Verify which active dataset and runtime the operator uses before claiming visibility. Preserve exact unknowns and do not invent medical targets.
- **Progress receipt (2026-12-08):** the live app now routes an unconfigured dataset to a source-linked profile setup and seven-day build flow. Supported setup/restart completed and runtime health is green; a headless capture confirms the form is served on port 20002. The form is prefilled with the operator-provided age, sex, weight and an activity estimate, while height remains blank. No personal week or shopping evidence has been generated. This receipt records deployed progress only; the acceptance remains open.
- **Progress receipt (2026-12-08, follow-up):** when initial generation has unresolved slots, setup now queries Explore for eligible curated starters matching those slots, saves their source-attributed revisions, and retries. Type-check passes and the updated scenario is live and healthy. Personal schedule and grocery acceptance remain unverified until the height input is supplied and the plan is generated.
- **Progress receipt (2026-12-08, live first week):** applied the baseline the operator had supplied using the real setup flow. The active dataset now has a saved 21/21-slot week and an ingredient-quantity grocery list. Four distinct recipes repeat across the week. Nutrition inspection shows about 1,012 kcal and 50.3 g protein on Tuesday; the configured protein range is 97.9–130.6 g, several other targets are below bounds, and some nutrient evidence is incomplete. Calories/fat remain unscored because height is blank; pantry stock and checkout prices are unknown. This is deployed progress, not acceptance. OF-009 remains open.
- **Constraint evidence (2026-12-08):** read-only `PreviewProfile` reports 4 matching meals with the current no-equipment profile and 15 with a cooktop added. No equipment was supplied, so none was assumed. The plan remains too repetitive and nutritionally inadequate; OF-009 stays open.
- **Progress receipt (2026-12-08, Nutrition visibility):** added a localized notice to Nutrition explaining that energy and fat targets are absent until height is entered, with a direct link to setup. `pnpm run type-check`, production build, supported scenario restart, and a live Playwright capture passed; the scenario is healthy. Connected Health lookup was denied in this Full Access session. This surfaces the missing input but does not resolve it; the existing plan still has unmet targets and four repeating recipes, so OF-009 remains open.
- **Progress receipt (2026-12-08, expanded nutrient evidence and portion correction):** embedded USDA SR Legacy values for 17 additional nutrient fields across starter foods, added source-linked adult reference targets, and reconciled starter evidence to immutable revisions. Iodine and niacin-equivalent source values remain unknown. A live generated draft exposed an optimizer regression that tripled every meal quantity; removed quantity scaling and restarted the scenario healthy. The new draft shows 21/21 slots at one portion, but only four distinct recipes and “More evidence needed” for every day. The saved plan remains unchanged. Height and kitchen equipment are still missing, and the live week is not grocery-ready; OF-009 remains open.
- **Progress receipt (2026-12-08, applied live week):** added and saved four no-appliance, source-attributed vegan starters to the active account and applied the reviewed full week as plan revision 2. Live Week shows 21/21 slots and Groceries shows 27 items. Across seven days, protein is 98.2–120.2 g, fiber 47.4–58.7 g, vitamin C 95.2–113.0 mg, and B12 3.5 µg. The Silk product-label source resolves B12 and contributes known D/iodine values; the daily totals remain below those targets for D (4.375/15 µg) and iodine (21.875/150 µg). Choline is 206–254/550 mg, niacin equivalents are unknown, energy is 1,709–1,753 kcal without a personalized target because height is missing, and the plan repeats six recipes with the same breakfast daily. Pantry stock and prices are unknown. This improves the active grocery list but does not meet the complete-nutrition acceptance; OF-009 remains open.
- **Progress receipt (2026-12-08, fortified savory breakfast draft):** added the label-backed fortified soymilk to a second eligible vegan meal and deployed the migration healthy. A fresh seven-day review draft keeps protein in the configured range and raises B12/D totals on six days, but it still repeats the overnight breakfast daily. The current saved week was left at revision 2 because that draft does not improve variety. Height, the personalized calorie target, remaining D/iodine/choline gaps, and purchase evidence remain open.
- **Progress receipt (2026-12-08, live revision 3):** made the savory tofu starter breakfast-only, reconciled the active starter copy to revision 3, restarted Nooch healthy, and applied a new 21/21-slot week to the active account. Fresh browser captures verify breakfast rotation and a 28-item grocery list. Across the seven live days energy is 1,570–1,772 kcal with no personalized energy/fat target, protein 100.9–130.7 g, vitamin D 3.125–4.375/15 µg, iodine 15.625–21.875/150 µg, choline 175.736–308.584/550 mg, vitamin E 11.079–14.331/15 mg, and niacin equivalents unknown. Stock and prices are unknown. The app is live and materially changed, but the user's complete-nutrition and shop-ready acceptance remains unmet; OF-009 stays open.
- **Progress receipt (2026-12-08, live revision 4 and evidence labeling):** derived niacin equivalents for 40 USDA SR Legacy foods from both reported niacin and tryptophan fields using NIH ODS/Food and Nutrition Board's 1:60 convention; cells without both inputs remain unknown. Reconciled the active starter copies and applied plan revision 4. Fresh live nutrition views show 31.089–39.322 mg NE/day (16 mg RDA) with four unresolved ingredient contributions. The UI now calls NASEM Adequate Intakes “Adequate Intake (AI)” instead of a strict minimum. The healthy live app still shows 1,570–1,772 kcal/day without height-based targets, vitamin D/iodine/choline/vitamin E gaps, and unknown pantry stock/prices. Evidence: `/tmp/nooch-plan4-nutrition-live.png`, `/tmp/nooch-plan4-ai-label-final.png`, `/tmp/nooch-plan4-groceries-live.png`. OF-009 remains open.
- **Progress receipt (2026-12-08, profile and saved snack week):** verified the active profile stores age 30, male, 81.6 kg, 177.8 cm, active, with breakfast/lunch/dinner/snack. Fixed the setup slot parser and the existing-plan regeneration path so saved profile snack slots are retained and added each day; added the missing Snack setup label. Regenerated and applied a live seven-day plan at revision 5 with 28/28 slots, including seven snacks. The saved-plan API persists assignments but omits the preview's nutrition-fit assessment; the generated preview marks all seven days incomplete and materially under the 3,137 kcal target, with unresolved choline, vitamin D, and iodine. Do not treat it as grocery-ready; OF-009 remains open. Current live capture: `/tmp/nooch-week-snack-saved.png`.

### OF-010 — 2026-12-08 — Visible meal imagery and 100+ meals

> "Also as of 1:38pm, the ui is still looking bad. I'm not seeing any of the images for the mealss, and it looks like htere's only 13 meals in there as opposed to the 100+ or whatever we agreed on. very disappointing progress so far"

- **Source:** operator correction during the active Nooch maturity goal.
- **Status:** `open` — the live local UI must visibly render meal imagery and expose a useful library of at least 100 real meals, consistent with the agreed goal. Verify both in the served app and the source-backed catalog before closing.
- **Progress receipt (2026-12-08):** reproduced the 13-card local page with placeholder art; updated the production UI media registry so reviewed artwork explicitly supports unchanged private recipe revision 3, rebuilt, and captured the served page showing real photos on compatible cards. UI type-check and focused media suite passed (21/21). Acceptance remains open: 13 saved meals are visible, the starter catalog has about 20 entries, only seven starter keys have bundled artwork (including non-vegan meals), and the 101 distinct vegan meal/artwork/nutrition-evidence floor is unmet. The supported lifecycle restart did not dispatch because another repository refresh held the build lock; the UI build is already served from the live dist directory.
- **Progress receipt (2026-12-08, fresh live capture):** a new browser-rendered local capture at `/tmp/nooch-live-current-viewport.png` shows 24 saved meals; live ListRecipes confirms 24 records, 21 tagged plant, and the rendered DOM has seven artwork images total (including non-vegan meals). The first viewport shows one photo. This verifies the prior 13-card capture was stale while confirming the user's imagery and scale concern remains valid. Image Tools resolution is currently blocked by its stale root CLI host-inventory call timing out; the supported restart entered artifact preparation but did not stop the healthy running instance. No new generation was submitted because the historical spend against the US$15 cap is incomplete. OF-010 remains open.
- **Progress receipt (2026-12-08, live additions):** added four published Nooch-developed plant recipes through the active local recipe API with exact pinned food-catalog revisions and explicit amounts/instructions. Live UI now reports 28 shown / 29 saved (one archived draft), with 25 active plant-tagged meals; only seven of 28 active cards have artwork. A fresh 28-slot preview fills all seven days with 11 distinct recipes, but every day remains nutritionally incomplete and the saved plan stays at revision 4 / 21 slots. Energy is 1,940–2,695 vs 3,137 kcal, choline 196–365/550 mg, vitamin D 4.1–8.8/15 µg, iodine 15.6–43.8/150 µg; protein exceeds its upper bound on four days. Preview not applied. OF-010 remains open.
- **Progress receipt (2026-12-08, live meal-card art):** packaged five CC BY 2.0 images from Openverse/Flickr with creator and license links; exact live recipe ID/revision compatibility; visible “Serving inspiration” labels; and local WebP renditions. First four new live cards now render photos in fresh capture `/tmp/nooch-live-artwork-final2.png`; a fifth updated brown-rice/edamame card also has a rice-bowl image. The meal-media build succeeded. This is a small visible improvement only: collection remains 28 meals, many cards still need appropriate artwork, the 101-meal catalog is unmet, and the fresh seven-day 28-slot planning preview has unresolved nutrient adequacy and was not saved. OF-010 remains open.
- **Progress receipt (2026-12-08, latest live week capture):** after saving the requested snack slots, `/tmp/nooch-week-snack-saved.png` shows all seven days with four assigned meals per day (28 total). It confirms the imagery gap in this surface: most recipe cards use leaf placeholders, and some artwork tiles are visually poor at this size. The 28-active-meal collection is still far below 101, and the five inspiration photographs do not qualify as exact-recipe generated artwork. OF-010 remains open.
