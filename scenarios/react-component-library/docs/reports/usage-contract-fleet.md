# React UI usage-contract fleet

## 2026-12-14 · Adoption test calibration

The follow-up consumer scan covered 116 UIs. The adoption rule now reports 127 findings, down from 187. Comparing all 123 previously flagged tests with the TypeScript parser confirmed 63 direct runtime loads and 60 false reports. The Go scanner agreed on every file and first load line in this sample. A direct import flags a test for ownership review. It does not establish that the assertion belongs in RCL.

After calibration, the control and surface lifecycle tests moved to the RCL library suite. Four Web Console test files and six other scenario test files no longer own shared assertions. The 116-UI follow-up reported 117 adoption findings, including zero in Web Console. The adoption ceiling is now 117.

Run `pnpm test:library public-control-contracts experience-surface-lifecycle ExperienceSurface.behavior` from the RCL UI to exercise the 25 shared checks.

The paired snapshot below predates this calibration. The AlertDialog and Form failures remain open.

## 2026-12-14 · Published and draft checks

Both scans covered 116 React UIs and 9,152 files. All 107 eligible assets declared contracts.
The fleet check now counts adoption rules alongside component call sites, so the totals below have a broader scope than November's figures.

| Finding | Published | Draft |
|---|---:|---:|
| AlertDialog | 1 | 0 |
| Form | 4 | 0 |
| Overlay | 9 | 9 |
| Select.options | 1 | 1 |
| standard_component_adoption_contracts | 187 | 187 |
| standard_component_location | 916 | 916 |
| standard_component_version_staleness | 21 | 21 |
| standard_design_token_bypass | 205 | 205 |
| standard_no_raw_hex | 114 | 114 |
| standard_raw_primitive_overuse | 1067 | 1067 |
| standard_unused_custom_component | 125 | 125 |
| **Total** | **2,650** | **2,645** |

The published check fails on one AlertDialog and four Form children. The draft check passes the count limits with 2,645 findings still open. Both keep the zero limits on AlertDialog and Form. Each remaining ceiling was lowered to the larger observed count where possible.

The shared export detector now excludes object literals, typed option arrays and React contexts. Comparing the EX7 status-label snapshot with the draft run removed 14 false reports across location and unused-export checks. Tests retain findings for unused function, arrow, memo and forwardRef components.

Run from `scenarios/react-component-library/ui` with the published contracts first.

    pnpm usage-contracts:fleet
    node scripts/check-usage-contracts.mjs --all-react-uis --draft-contracts --ratchet-file scenarios/react-component-library/ui/usage-contract-ratchet.json

## Historical scan · 2026-11-24

Measurement on 2026-11-24. Scope: **114 React UI trees, 8,850 source files, 0 findings**. The scan inspects published RCL contracts at call sites. The per-contract downward ratchet is stored in `ui/usage-contract-ratchet.json` and enforced by `pnpm usage-contracts:fleet`.

| Contract | Latest findings |
|---|---:|
| AppShell | 0 |
| Card | 0 |
| ContextMenu | 0 |
| ContextMenu.items | 0 |
| DataTable.columns | 0 |
| DataTable.rows | 0 |
| ExperienceSurface | 0 |
| FullPageDrawer | 0 |
| Overlay | 0 |
| PlanSummary.facts | 0 |
| RadioGroup.options | 0 |
| Select | 0 |
| Select.options | 0 |
| SettingsList | 0 |
| Tabs | 0 |
| Tabs.items | 0 |
| Timeline.events | 0 |
| **Total** | **0** |

The November fleet lint ran through the provider-owned command and its downward-only ratchet passed: all 17 categories are at zero and below their baselines. The command still exits 1 because the catalog coverage subgate is red: 98/105 eligible contracts. Missing latest declarations are AppNotificationSettings 1.0.6 and page-section 0.1.0; stale contracts are AppShell 2.1.8, AsyncBoundary 1.0.12, BottomNav 1.5.8, List 1.2.0, and markdown-renderer 0.5.4. This is a source command result; the live Test Genie provider still needs an allowed lifecycle refresh before a post-fix server receipt can be claimed.

## Historical scan · 2026-11-15

At that measurement the fleet contained 114 React UI trees, 8,802 production source files and 25 findings. The table below compares the initial scan and final 11-15 census.

| Contract | Initial findings | Current findings | Change |
|---|---:|---:|---:|
| AppShell | 2 | 1 | −1 |
| AppShell.items | 3 | 0 | −3 |
| Card | 1 | 1 | 0 |
| ContextMenu | 2 | 1 | −1 |
| ContextMenu.items | 2 | 0 | −2 |
| DataTable.columns | 1 | 0 | −1 |
| DataTable.rows | 16 | 0 | −16 |
| ExperienceSurface | 2 | 0 | −2 |
| FullPageDrawer | 4 | 0 | −4 |
| Overlay footer | 32 | 19 | −13 |
| PlanSummary.facts | 4 | 0 | −4 |
| RadioGroup.options | 13 | 0 | −13 |
| ResponsiveDialog | 1 | 0 | −1 |
| Select | 7 | 0 | −7 |
| Select.options | 19 | 0 | −19 |
| SettingsList | 3 | 3 | 0 |
| Tabs | 4 | 0 | −4 |
| Tabs.items | 3 | 0 | −3 |
| Timeline.events | 2 | 0 | −2 |
| **Total** | **121** | **25** | **−96** |

The per-contract ratchet compares against a 100-finding baseline and passes at 25 findings (−75). The scan command is `pnpm usage-contracts:fleet` from `scenarios/react-component-library/ui`; its JSON output includes the per-contract totals and ratchet comparison.

False-positive evidence is reported as three separate, unpaired snapshots. The initial systematic n=60 sample found 38 false positives (63.3%) at 121 findings. A later systematic n=50 sample found 18 false positives (36%) at 69 findings. After consumer edits reduced the fleet to 25 findings, the complete census found 1 false positive (4.0%); there were fewer than 50 findings to sample, so the census was not expanded with duplicate rows. The methods, finding labels and snapshot hashes are in `runs/ee-forcing-functions-20261115/evidence/usage-contract-fp-before-20261115.md`, `usage-contract-fp-sample-20261115.md`, and `usage-contract-fp-final-census-20261115.md`. Rates are descriptive, are not paired, and do not estimate false negatives.

An intermediate 26-finding scan failed the ratchet because Nutrition Planner's Today swap declared two primary actions. That call site was corrected to one primary; the final 25-finding fleet scan passed.
