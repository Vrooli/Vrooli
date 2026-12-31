# Experience Phase

The `experience` phase is the single Test Genie verdict for a scenario's served UI. `ui-health` owns this phase and evaluates static UI contracts, runtime render and interaction evidence, and the shared artifact-backed visual/layout evaluator. Experience Manager separately validates authored `scenario-experience-spec/v1` contracts through `experience-contract`; it does not create a second served-UI verdict. It runs in **execution mode** (`IncludeExecution: true`) and produces one consolidated report covering: `ui/manifest.json` bindings + slot directories + overlay rules; static UI-interop rules; net-new UI standards (i18n parity, design-token/no-raw-hex, a gating axe harness, PWA/viewport, tsconfig-strict, eslint stability); UI-bundle freshness (the canonical content-hash engine — a stale bundle gates); and a **Device Control runtime render + iframe-bridge handshake** group. The runtime group absorbed the retired native `smoke` phase.

Test Genie checks that the target has a UI. UI Health owns the Device Control dependency and checks browser availability when it captures runtime evidence. An unreachable browser, unavailable UI or incomplete evidence yields `NOT_EVALUATED` unless a real defect takes precedence. Static-only runs report `runtime_not_evaluated_static_only`. A runtime maturity rung can advance only when every configured viewport has downloadable screenshot, DOM, layout, viewport provenance and handshake or interaction evidence.

When the selected `experience` phase is not evaluated and no phase reports a real defect, Test Genie persists the suite verdict `NOT_EVALUATED`. Its `success` field is false and the command exits non-zero. This verdict also takes precedence over `PARTIAL` when another required phase is skipped or unavailable; a real failing phase takes precedence over both and keeps the suite verdict `FAIL`.

Accuracy evidence is scored against frozen, independently adjudicated cases with exact subject and evaluator build provenance. See the [UI verdict trust scoring contract](../../concepts/ui-verdict-trust-scoring.md); rates are withheld until the `experience` phase has 50 eligible independent snapshot clusters.

This phase declares a [Phase Capability Contract](../../concepts/phase-capability-contract.md); the sections below follow the required remediation-doc skeleton.

## North Star

Every UI dimension is fully clean across the ladder: the manifest contract is authoritative and ready for downstream providers; the UI is fully proxy, tunnel, localhost, and iframe safe; freshness is fully clean and ready for downstream runtime validation; browser-driven render, handshake, console, network, and visual validation is fully clean; project standards are fully clean and self-healing for the mechanical subset; and installability, launch, offline, and declared platform capabilities are fully clean. At maximum maturity the UI is a **native-feeling, embed-safe web app** whose every surface is verified, not merely free of findings — the top rung of the deepest capability (`pwa_native_readiness` L5) is the aspiration the whole phase steers toward.

## The rungs and their gates

The `experience` phase reports a ladder per capability. Each rung is monotone (it implies the one below); the top rung of each ladder is that capability's North Star and its next unlock is the single highest-value move toward it.

| Capability | Rungs | Top rung (North Star) | Example next unlock |
|---|---|---|---|
| `manifest_contract` | L0 No UI surface → L5 Contract authority | UI manifest contract fully clean, ready for downstream providers | L1→L2: declare a known template and compatible contract shape |
| `interop` | L0 Not embeddable → L5 Interop complete | Fully proxy, tunnel, localhost, and iframe safe | L2→L3: harden shortcut, focus, viewport, and server behavior |
| `freshness` | L0 Unknown bundle → L5 Freshness authority | Fully clean and ready for downstream runtime validation | L2→L3: wire freshness + code-facts authority into the provider |
| `runtime_render` | L0 Not runnable → L5 Runtime complete | Browser-driven UI validation fully clean | L2→L3: clean console, network, asset, and page-error checks |
| `project_standards` | L0 Standards absent → L5 Standards complete | Fully clean and self-healing for the mechanical subset | L2→L3: clean i18n parity, token use, a11y harness, strict config |
| `pwa_native_readiness` | L0 No install surface → L5 Native ready | Installability, launch, offline, and platform capabilities fully clean | L1→L2: register a service worker with offline app-shell fallback |

## What each finding means

Each finding caps the capability it names at the rung below its impact; only ERROR/BLOCKER severities fail the phase, so WARNING/INFO findings are honest, non-failing debt. Representative codes (full inventory in the descriptor `maturity.findings` map):

| Code | Capability | Caps at | Severity | Fails phase? |
|---|---|---|---|---|
| `service_json_missing` / `service_json_invalid` / `template_unknown` | manifest_contract | L0 | ERROR | Yes |
| `contract_kind_mismatch` / `slots_empty` / `overlay_unknown_slot` | manifest_contract | L1 | ERROR | Yes |
| `interop_relative_base` / `interop_router_basename` / `interop_helmet_frame_ancestors` | interop | L1 | ERROR | Yes |
| `interop_h_screen` / `interop_shortcut_relay` | interop | L1 | WARNING | No |
| `freshness_ui_bundle_stale` | freshness | L2 | ERROR | Yes |
| `runtime_load_failed` / `runtime_handshake_failed` / `runtime_bas_execution_failed` / `visual_pixel_blank` | runtime_render | L3 | ERROR | Yes |
| `runtime_console_errors` / `visual_text_clipped` | runtime_render | L3 | WARNING | No |
| `runtime_not_evaluated_static_only` / `runtime_skipped_*` / `runtime_evidence_incomplete` | runtime_render | L0 | INFO | The phase is `not-evaluated` and never passes |
| `standard_tsconfig_strict` | project_standards | L4 | ERROR | Yes |
| `standard_i18n_locale_parity` | project_standards | L4 | WARNING | No |
| `standard_a11y_harness` | project_standards | L4 | ERROR | Yes — applicable UI scenarios require the axe dependency, canonical helper, and baseline test |
| `pwa_manifest_install_fields` / `pwa_service_worker_offline` | pwa_native_readiness | L1–L3 | WARNING | No |

## The canonical fix

- **Manifest-contract findings** → repair `ui/manifest.json` and `service.json`: declare a known `template`, fix contract kind/schema, populate slots and overlays, and align slot directories on the filesystem. Some (`slot_dir_missing`, `slot_parent_dir_missing`) have implemented safe fixers.
- **Interop findings** → adopt the relative Vite base, router basename, proxy-preserved API base, iframe bridge, and frame-ancestor helmet; remove hardcoded localhost. `interop_h_screen` and `interop_protective_comments` have safe fixers.
- **Freshness findings** → rebuild the UI bundle so its content hash matches source (`freshness_ui_bundle_stale` gates); a stale bundle means the running UI does not reflect committed code.
- **Runtime-render findings** → fix the live render: repair the iframe handshake, clear console/network/page errors, resolve visual defects (blank pixels, broken assets, viewport overflow, unsafe edge tap zones), and restore any missing artifact channel before claiming a visual pass. `runtime_bas_execution_failed` means Device Control itself failed before the handshake; its message includes the Device Control execution ID and causal error, which should be inspected in the execution timeline rather than misdiagnosed as a scenario bridge timeout.
- **Project-standards findings** → restore i18n locale parity, replace raw hex with design tokens, add the required axe dependency, canonical helper, and baseline harness test, enable strict tsconfig, and satisfy React-stability lint. Several (i18n parity, tsconfig-strict) have implemented mechanical fixers. The harness is a static gate for UI scenarios; live browser unavailability is `not-evaluated`, never a static pass.
- **PWA findings** → complete install metadata, launch scope, service-worker offline fallback, and optional platform fields to climb toward native readiness.

## How to verify

```bash
# See the current rung, gaps, and next move for every capability:
ui-health validate scenario <scenario>
ui-health validate scenario <scenario> --static-only   # static groups only, no Device Control

# Or drive it through Test Genie and read the per-phase scorecard:
vrooli scenario test <scenario> --phases experience
test-genie runs findings --scenario <scenario>
```

## How It Runs

Test Genie calls the `ui-health` provider through `scenario-validation/v1.ScenarioValidationService.ValidateScenario` with `include_execution: true`. The provider runs its static groups always; when execution is requested and the scenario has a UI, it resolves the running UI via discovery and drives Device Control for the render + handshake check, then returns shared `status` plus `assessment.findings`.

Equivalent human operator flow:

```bash
ui-health validate scenario <scenario>            # full report (static + runtime)
ui-health validate scenario <scenario> --static-only   # static groups only, no Device Control
```

## Opt-Out

Skip for a single run:

```bash
test-genie execute <scenario> --skip experience
```

Disable per scenario via `.vrooli/testing.json`:

```json
{
  "phases": {
    "experience": { "enabled": false }
  }
}
```

## Configuration

Per-scenario timeout override via `.vrooli/testing.json` (default: 60s):

```json
{
  "phases": {
    "experience": { "timeout": "120s" }
  }
}
```


## Experience contract boundary

The `experience` phase above owns the one served-UI runtime verdict. To validate authored experience intent (`experience/index.json`, pages, journeys, bindings, and claim definitions), run Experience Manager's separate contract phase:

```bash
experience-manager validate scenario <scenario>
vrooli scenario test <scenario> --phases experience-contract
```

The contract result is scoped to authored intent and its reconciliation against evidence. It does not replace, alias, or duplicate the `experience` phase verdict.

## Styles, accessibility and installation

The static presentation group runs alongside interoperability checks. UI Health evaluates 15 source checks even when browser execution is disabled.

- Colour and typography cover `has-color-system`, `has-typography`, `custom-font-loaded`, `wcag-aa-contrast`, `dark-mode-contrast`, `color-scheme-declared` and `reduced-motion-support`.
- Browser and home screen checks cover `theme-color-present`, `theme-color-consistency`, `theme-color-design-token`, `standalone-capable`, `ios-statusbar-safe-area`, `manifest-completeness`, `manifest-identity` and `public-asset-convention`.

Preview the named rule before applying a repair. Relocating public assets can also rewrite references in a manifest and service worker. Theme and typography decisions that require a designer remain manual. The [branding phase](../branding/README.md) handles identity and approved artwork.

### Verify an iPhone Home Screen launch

In Safari, add the app to the Home Screen with **Open as Web App** enabled. Launch it from that icon and check standalone mode, the header and controls with a sheet open. Compare a new installation with an older one because launch settings can persist. Preserve existing app data.
