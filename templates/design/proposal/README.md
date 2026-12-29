# Design proposal — the one configurable place to propose UX/app design

This folder is the **shared contract** for proposing (or redesigning) any web/app
experience, whatever the language or framework. It exists because the setup kept
producing work *divorced from the target*: a proposal that ignores the app's real
style, or that never looked at the app as it is today. The spine is one file —
`proposal.json` — and one skill — `design-proposal`.

Read this once. It is the parameter space every producer and validator consults.
`docs/design/design-proposal.md` is the one read-path that says *how* to run it.

## The three hard rules

1. **Capture first.** A proposal is grounded in a real capture of the target's
   current state (its pixels, outline and style census). `grounding.required:true`
   makes a proposal without a capture record *incomplete*, not merely lower-scored.
   The capture is cheap and is the difference between a design and a guess.
2. **Reuse the target's own style.** Derive the visual system from the target, not
   from taste in the abstract: its design kit (`DESIGN.md` `id:` → `templates/design/<kit>/`)
   if it has one, else the captured style census (its real colors, type, spacing, radii).
   `style.source` says which, and `style.constraints` records what is binding.
3. **Never fabricate state.** An absent value is not `0` and not healthy. Every
   picture carries a fidelity label (`captured | composited | rendered | sketch`).
   A `sketch` is a floor to exceed, never a spec to copy.

## The capture step (executable, one engine)

Capture is not a file you assert; it is a command you run. `propose.py capture --folder <work>` runs the one engine — `react-component-library page capture` (a `ux-capture-set.v1` bundle: verified pixels per view + an editable frozen page per view + outline) — for the work's `target`, and prints the bundle. A proposal's grounding is then *verified* against that bundle's census, not trusted:

- the census is **fresh** (within `grounding.max_age_days`);
- the proposal's declared `typeFamily` and `reservedAccent` are **the capture's own** — a substituted face or palette fails;
- the entry keeps the target's **shell** (`grounding.shell_markers` are present).

An unverifiable grounding is **incomplete**, never a pass. This is the guard against the real failure: a proposal built from a stale capture, or one that quietly swapped the app's type and colour.

## Framework-agnostic by construction

A work is a folder with an entry file plus this config. `target.framework` is free
text (`react-vite`, `svelte`, `static`, `clojure-shadow`, …); nothing here requires
React, TypeScript, RCL, a build system, or a scenario. `compose.rcl` and
`validators.*` are the **knobs** that let the same spine serve a scenario-in-RCL and
a from-scratch static page without pigeonholing either.

## The config (`proposal.json`)

Schema: [`proposal.config.schema.json`](proposal.config.schema.json). Example:
[`example.proposal.json`](example.proposal.json). Fields, and the knobs your
message asked for:

| Field | Meaning | Configurable? |
|---|---|---|
| `work`, `kind`, `posture` | Identity; `kind` is a `tools/deliverable-records` kind (`ux-preview`, `landing-page`, `prototype`…). `posture` is `strict` \| `adaptive` \| `open` (guidance is a launchpad, never a ceiling). | — |
| `target` | `{type: scenario\|url\|file, name, route, url, framework, stack}`. Free-form framework; the review page only needs a served entry + evidence. | ✅ framework |
| `grounding.required` | If true, the version is **incomplete until the capture is verified**, not merely until files exist. | ✅ on/off |
| `grounding.artifacts` | The capture bundle files (pixels + a census `.json`). Verified against the census: fresh, right fonts, right palette. | — |
| `grounding.max_age_days` | How stale a capture may be before it no longer grounds a proposal (default 14). A reused, stale capture fails. | ✅ |
| `grounding.shell_markers` | Strings the target's shell shows (nav labels, the machine/selector, status). Each must appear in the entry — a proposal that replaces the app's own shell fails. | ✅ |
| `grounding.capture` | Which web-capture lenses to run (`L0-pixels`, `L1-frozen`, `L2-outline`, `L3-style-census`, …), routes/steps, viewports, themes. Run with `propose.py capture`. | ✅ lenses/routes |
| `style.source` | `captured` (derive from the census) \| `kit` (use `style.kit`) \| `both`. `kit:"auto"` resolves the target's `DESIGN.md` id. | ✅ |
| `style.tokens`, `style.constraints` | Path to the target's real tokens (e.g. `ui/src/styles/tokens.css`) and the binding rules (reserved accent, type family, radius). | — |
| `style.direction`, `style.aesthetic` | The executable art direction this proposal commits to: `direction` is a short thesis; `aesthetic` is an id from `templates/design/aesthetics/`. `aesthetic-fit` reads these and the operator's banned list (`templates/design/avoid.json`) — a proposal that names no direction, or names a banned look, fails. | ✅ |
| `compose.rcl` | `off` \| `on` \| `adopt-only`. **Off by default**: RCL is a tool, not a gate. When on, adopt governed primitives; when off, build scenario-native against `style.constraints`. | ✅ **the RCL knob** |
| `compose.fidelity` | The label the work aims to deliver (`rendered`/`composited`). | — |
| `validators.mechanical` | Which mechanical checks run: `bytes`, `tokens`, `slop`, `aesthetic-fit`, `contrast`, `breakpoints`, `budgets`, `style-fidelity` (does it actually use the target tokens?). Builtins in `tools/assessment/checks.py` or a studio command. A declared check with no sensor in `tools/assessment/sensors.json` is reported skipped with a reason, never silently passed. | ✅ |
| `validators.rcl` | RCL catalog/story/style-fit checks. Independent of `compose.rcl`. | ✅ |
| `validators.deviceControl` | Native-device evidence (real render, status bar, touch) via `device-control`'s visual intelligence. **Off by default; wire it where a real-device read changes the verdict.** | ✅ **the device-control knob** |
| `validators.lighthouse`, `validators.critic` | `performance-health` scores; a declared critic (`critic:web-reviewer-v1`). | ✅ |
| `selfAssess` | `sensorsReserve` (share of climb work reserved for building sensors while trust is low — mirrors `sensors.json`), `ratingsOptional`, `aiMarked`. Operator ratings are **optional and never required to calibrate**. | ✅ |

## How it plugs into the proven core (don't duplicate)

- **Ledger:** one version = one `tools/deliverable-records` record (`kind` above),
  with its `fidelity` and grounding hash. Studios are views over it.
- **Sensors:** `validators` map to `tools/assessment/sensors.json`. A check the
  studio owns is a `command` check; a critic is a `critic:` sensor. The engine
  already models operator > critic (capped by failed check) > check floor, and a
  `reserve` for sensor work — proven in `tools/assessment/Assessment.lean`.
- **Owners:** a finding routes to a `tools/assessment/owners.json` owner (`scenario`,
  `skill`, `tool`, `process`). A proposal that reveals a missing capability routes
  to the owning skill/tool, not to the page alone.

Nothing here writes its own ledger, its own rules, or its own capture. It composes
the owners that already exist.
