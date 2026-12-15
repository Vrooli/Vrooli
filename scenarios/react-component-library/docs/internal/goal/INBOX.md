# RCV-37 outcome

- **Status:** Done, within the visible checkout.
- **Changed:** `api/internal/gatedecl/declarations.json` now describes only the checks made by the RTL, reduced-motion, performance, and documentation gates. The removed `visual` ID remains absent. Four descriptions are derived from explicit rule records in `api/internal/gatedecl/rules.go`; `TestDescriptionsMatchDeclaredRules` locks them together.
- **Line delta:** declarations: 0 (four replacements); test: +35; rules: +31; this inbox: +8.
- **Verification:** `GOWORK=off go test ./internal/gatedecl -run '^TestDescriptionsMatchDeclaredRules$' -count=1` → `ok react-component-library/internal/gatedecl 0.012s`.
- **Correction:** My initial search was scoped to the scenario subtree, so I incorrectly reported the effort documents as unavailable. They are present under `.vrooli/work/design-capability-maturation/`; I read `CHARTER.md`, `SUPERVISOR.md`, map/04 §6.3, `history/COORDINATION.md`, and the RCV-06/RCV-09 evidence. RCV-06 names `unit`, `interaction`, `accessibility`, and `responsive`; the focused test now asserts those IDs and `visual` remain absent.
- **Finding:** The RTL validator compares captured inline-position bounds; reduced-motion compares captured transition and animation durations; performance checks current story DOM and mount budget measurements; documentation checks for adjacent TSDoc on exported implementation symbols. Prior gate descriptions promised broader behavior than these validators establish.

# RCL-55 outcome

- **Status:** Submitted for manager verification. RCL-55a corrected the acceptance metric to include every locally defined name absent from the canonical source, whether used or unused. No consumer styles or shared assets changed.
- **Files / line delta:** `ui/scripts/consumer-token-audit.mjs` +112; `ui/scripts/consumer-token-audit.test.mjs` +36; `ui/scripts/consumer-token-allowlist.json` +1 (`{}`); this inbox +8.
- **Existing scan check:** RCL's `api/internal/adoptions/scenario_tokens.go` scans per-scenario declarations and runtime writers for adoption preflight, but does not compare source uses, unused definitions, or the canonical token dictionary. No package-level fleet audit existed.
- **Verification:** `node --test ui/scripts/consumer-token-audit.test.mjs` → 3 passed, 0 failed. Exact checklist command `node ui/scripts/consumer-token-audit.mjs --all --json` (from this scenario) emits 137 rows and asserts `{ allScenariosReported: true, undefinedUsedTokens: false, definedNoncanonicalTokensOutsideAllowlist: false, definedUnusedTokensOutsideAllowlist: false }`; exit 1. Totals are 543 undefined uses, 2,331 defined noncanonical names across scenario rows, and 1,522 defined-unused names. The previous two totals are unchanged. Complete JSON was captured at `/tmp/rcl55a-consumer-token-report.json` for this session.
- **Blocker:** The zero-finding assertions cannot pass until consumer names are migrated or explicitly allow-listed; consumer changes are outside this dispatch and RCL-56 owns migration. The checklist's 679 noncanonical-name baseline does not match this live scan (2,331 scenario rows / 916 distinct names); I preserved the measured output rather than hiding the discrepancy. The report exposes every definition, including allow-listed ones, and assertions count only names outside the declared allow-list.
- **New candidates:** None.

# ADP-03 Badge API audit

- **Status:** Submitted; no Badge caller or fork changed.
- **Scope evidence:** The source tree currently contains 9 `ui/src/components/ui/badge.tsx` files, not the 16 listed in the dispatch inventory. `fleet-adoption-census.mjs` defines selected local kit files with `KIT_NAMES = button, input, card, textarea, dialog`; Badge files are excluded from `localKitCopies`, `localKitFiles`, and its selected-kit `--enforce` check.
- **Released API checked:** `@vrooli/react-component-library/Badge/1` exports a span with `tone` (`neutral | info | success | warning | danger`), children, and standard span attributes. It does not expose `variant`, `size`, interactive remove/click behavior, caller-defined colors, or variant class factories. Its shared CSS owns border, radius, padding and tone colors.
- **Custom API gaps retained:**
  - `scenarios/agent-inbox/ui/src/components/ui/badge.tsx`: caller-defined color plus interactive click/remove and nested remove button.
  - `scenarios/agent-manager/ui/src/components/ui/badge.tsx`: `variant` values `default`, `secondary`, `destructive`, `success`, `warning`, `outline` and variant-specific presentation; not the released tone contract.
  - `scenarios/audio-tools/ui/src/components/ui/badge.tsx`: `variant="primary"` and local variant styles are outside the released tone contract.
  - `scenarios/git-control-tower/ui/src/components/ui/badge.tsx`: custom `staged`, `unstaged`, `untracked`, and `conflict` variants; `BadgeProps` is imported by a model type.
  - `scenarios/go-code-graph/ui/src/components/ui/badge.tsx` and `scenarios/typescript-code-graph/ui/src/components/ui/badge.tsx`: local `default` and `outline` presentation variants are not released tones. Their info/success/warning/danger meanings can map to tones, but doing so alone does not replace the full local API or presentation contract.
  - `scenarios/scenario-dependency-analyzer/ui/src/components/ui/badge.tsx`: `default`, `secondary`, and `outline` are local presentation variants, not released semantic tones.
  - `scenarios/tidiness-manager/ui/src/components/ui/badge.tsx`: custom `active`, `error`, `paused`, and `ghost` variants plus `size` (`sm`, `default`, `lg`).
  - `scenarios/vrooli-emulator/ui/src/components/ui/badge.tsx`: local `variant` styling and eight values (`default`, `secondary`, `outline`, `destructive`, `success`, `warning`, `error`, `info`) do not match the released tone API.
- **Line delta:** No source or test lines changed; this finding adds 22 lines to INBOX.
- **Verification:** Read the released `primitives/Badge/1.0.3/Badge.tsx` and `.css`, all 9 listed forks, and production Badge call sites. No caller was changed because none of the complete local component contracts is a direct API match; migrating only a subset of tone-like callers would leave the same local fork and mismatched presentation API in place.
- **New candidate:** Add Badge to the census's explicitly selected local kit family or a separate Badge API inventory, then assign each migration only after the supported semantic and style contract is explicit. Do not count the 9 observed files as 16.

# ADP-03 select follow-up

- **Blocker:** `scenario-dependency-analyzer/ui/src/components/ui/select.tsx` remains because its live callers use the Radix compound API (`SelectGroup`, `SelectLabel`, `SelectTrigger`, `SelectValue`, `SelectContent`, `SelectItem`) to visibly group graph and layout options. Released `Select/2` accepts a flat native `options` array and has no equivalent grouping-label API. Flattening would discard an intentional caller feature; no adapter was added.
- **Migrated:** Native select callers in audio-tools, data-backup-manager, and tidiness-manager use released `Select/2` with its explicit option records. Their per-scenario forks and the obsolete fork-specific tidiness select test were removed.

# ADP-03 tabs follow-up

- **Blocker:** `chart-generator/ui/src/App.tsx` and Scenario Dependency Analyzer's `ScenarioDetailPanel.tsx` and `GovernancePage.tsx` use the composable Radix `Tabs`/`TabsList`/`TabsTrigger`/`TabsContent` contract. Released `Tabs/1.3.9` accepts data-driven `items` and `panels`; no direct adaptation preserves those component props and per-slot classes.
- **Blocker:** Workspace Sandbox's settings dialog uses a flex-column root with its own separately scrolling panel container. Released `Tabs/1.3.9` has no root `className` or layout slot; moving the scroll wrapper changes strip/panel scrolling ownership. Keep its fork until a caller-level conversion preserves the fixed strip and scrolling panels.

# ADP-03a Badge draft-begin prerequisite

- **Status:** Blocked before source edits; no Badge draft lease was created.
- **Writer check:** The current local collaboration roster had no Badge writer. An Agent Manager running-run snapshot had 39 rows and no Badge/RCL Badge/ADP-03a labels, prompts or tags. External writer status remains unknown. `library/primitives/Badge/component.json` has an empty `draft` field.
- **Supported route:** `react-component-library components draft-begin react-component-library:Badge --json` returns `not_found: component "react-component-library:Badge" not found`. `react-component-library components index --json --verbose` reports 281 scanned / 17 indexed and the canonical design-root error `templates/design/vrooli-default/metadata.json not found`; current root has `DESIGN.md` and `kit.json` only. `components list --json` has no Badge row.
- **Disposition:** No Badge asset, consumer or test source was edited and no draft version was fabricated. Resolve the existing indexed-asset/design-root metadata prerequisite (tracked under RCL-83), then begin the Badge draft through the supported owner lifecycle and record the exact draft lease before edits. See `../../../../.vrooli/work/design-capability-maturation/evidence/ADP-03a.md` and `../../../../.vrooli/work/design-capability-maturation/history/COORDINATION.md`.

## ADP-03a attempt 2 resolution and current blocker

- The prior default CLI route result does not apply to the source-current API-only route. `http://127.0.0.1:17144/api/v1` is healthy; the scenario's expected and served identities match. `components index --no-reconcile --verbose --json` indexed 281 assets and `draft-begin` created Badge `1.0.4-draft.1` (version id `31531158-2494-4bf0-b3db-5fdff855dd69`). The exact lease is recorded in the design-capability `history/COORDINATION.md`.
- Current blocker is later in the lifecycle: owner `components check` passes and focused owner Vitest passes, but supported `components test` cannot complete browser captures because BAS Playwright returns 502 while waiting for the preview-ready marker; publish rejects that failed report. No consumers were edited, no release/export was published. See `.vrooli/work/design-capability-maturation/evidence/ADP-03a.md` for exact source deltas, report id and remaining paths.

# RCL-83 prerequisites

- **Draft lifecycle blocker:** `react-component-library components draft-begin react-component-library:CurvePlot --json` returns `not_found`. `components index --verbose --json` scans 281 assets but indexes only 17 and repeats `resolve design root: canonical templates/design with vrooli-default/metadata.json not found`; the checkout's `templates/design/vrooli-default` contains `DESIGN.md` and `kit.json`, not `metadata.json`. Restore canonical design-root metadata/index compatibility so the CurvePlot manifest is indexable and `draft-begin` can return a governed draft. Evidence: `.vrooli/work/design-capability-maturation/evidence/RCL-83.md`.
- **Supported-start blocker:** `make start` for `react-component-library` reaches its UI build but fails `library-pins-check.mjs` on fleet imports with exact version pins such as `@vrooli/react-component-library/Button/2.2.17` and `Dialog/1.3.12`; the package runtime build has already selected a degraded RCL artifact after CurvePlot TS2430. Reconcile the current pin violations that block the supported RCL UI build, preserving the major-pin or explicit allow-list contract. Evidence and representative log output: `.vrooli/work/design-capability-maturation/evidence/RCL-83.md` and `/home/matthalloran8/.vrooli/logs/react-component-library.log` (run `20261211-150152.646775540-3232331`).

# ADP-37bca outcome

- **Status:** Partial submission; only two of the currently eligible feature owners were simplified. The global acceptance remains open under ADP-37bcc.
- **Changed / line delta:** `ScriptResultsModal.tsx` shares one status mapping between icon and label (**−12**); `UsageHeatmap.css` groups identical heading rules (**0**). Attributed production + CSS delta: **−12**; tests: **0**.
- **Verification:** Focused modal suite **5/5** and UsageHeatmap suite **7/7**; TypeScript project check **exit 0**; targeted ESLint **0 errors, 5 existing `no-unnecessary-condition` warnings**. Current-source desktop/phone capacity heatmap captures show no horizontal overflow (document width equals viewport at 1440px and 390px). The sole HTTP 404 was the `/api/v1/health` probe.
- **Ownership and remaining:** The refreshed 117-path receipt joins to the shared-shell lease at **0** and ADP-30ba at eight TSX paths; those eight are excluded here. Five further changed paths were unattributed and left untouched. One inventory CSS path is already missing. **101** eligible exact paths remain unchanged; full source receipt, line counts, and hashes are in `.vrooli/work/design-capability-maturation/evidence/ADP-37bca-after-paths.tsv` (receipt hash `08793204886def87ea03b16c4c25ffae7098e6fb90c59e9ce2620b1688788efc`); proof and open reconciliation finding are in `.vrooli/work/design-capability-maturation/evidence/ADP-37bca.md`.
