# Video Floors

`packages/video-floors` is the single video rule and judgment registry. It turns the accepted video research into executable, calibrated checks with planted defects, without pretending to be an AI film critic or a whole-film score.

The package is shaped after `packages/design-floors`: JSON rules + calibrations, pure detectors, and a small CLI. It never reads `~/.vrooli/research` at runtime; thresholds and evidence grades are vendored here, and shared craft data lives in `templates/video/craft/`.

## What it checks

- **film** — legal archive charset, reference folder tree, required `dia`/`mx`/`fx` stems, stems-sum-to-mix residual, constant-frame-rate/geometry picture gate, picture/audio duration match.
- **text** — caption line/character limits, reading speed by family class, minimum hold, 2-frame-or-half-second gaps, destination safe zones, contrast, caption/overlay clashes, eased overlay motion, caption-family variety for films over 30 s.
- **audio** — destination loudness/true-peak targets from `templates/video/craft/audio/targets.json`.
- **script** — hook names the subject, declared `but`/`therefore` joins, explainer words-per-minute band.
- **package** — three title candidates, a thumbnail concept and an expectation contract before production.
- **poster** — one text peak, readable short-side type floor, <=9-word headline, no headline-only band above the picture, <=3 typefaces, no long body paragraph in the hero, 4.5% safe margin, measured text contrast (4.5:1 body / 3:1 display) and no text-block overlap.
- **judgments** — prompts that reviewers print/read and never count as pass/fail (`catalog/judgments/`).

Each rule has `evidenceGrade` (`spec`, `ship`, `estimate`, `judgment` or `measured`) and a source locator into the project research corpus. Operator ratings always outrank these checks.

## Commands

```bash
node packages/video-floors/bin/rules.mjs validate
node packages/video-floors/bin/rules.mjs list
node packages/video-floors/bin/rules.mjs kit fast-social
node packages/video-floors/bin/rules.mjs evaluate --input candidate.json --domain text --json
node packages/video-floors/bin/rules.mjs evaluate --input report.json --domain film,audio
node packages/video-floors/bin/rules.mjs evaluate --input poster-spec.json --domain poster
node packages/video-floors/bin/rules.mjs evaluate --input script.json --rules script-hook-names-subject,package-before-production
```

`evaluate` returns a `vrooli.video.floor-report/v1` JSON report with per-rule verdicts (`pass`, `warn`, `fail`, `na`) and measurements. It exits non-zero when any rule fails unless `--no-fail` is passed.

`validate` checks every rule against the schema, confirms the detector exists, and runs each rule's `broken`/`clean` calibration pair; a rule whose detector does not reproduce its expected verdict fails the package test.

## Consumers

- `tools/media-production/film.py` evaluates **film** and **audio** rules in `lint`/`check`.
- `tools/media-production/text_layers.py` emits a text-layer record and evaluates **text** rules.
- `tools/media-production/script_lint.py` evaluates **script** and **package** rules.
- `tools/media-production/poster.py` compiles posters from the 16-archetype registry and 10 slot layout templates in `templates/video/marketing/poster-layouts.json`, measures typography and image contrast, and evaluates all 9 **poster** rules.
- `templates/video/craft/text/kits.json` provides caption families, overlay roles, reveal choices and kit variety rules used by the text compiler.
- Prompt Manager skills carry judgment and point here; they do not copy thresholds.

## Adding a rule

1. Add `catalog/rules/<id>.json` matching `schema/rule.schema.json`.
2. Implement its detector in `bin/detectors.mjs` (pure function over a payload).
3. Add `catalog/calibration/<id>.json` with distinct `broken` and `clean` inputs and expected verdicts.
4. Run `node packages/video-floors/bin/rules.mjs validate` and `node --test bin/rules.test.mjs`.
5. Point at it from the relevant craft tool or record; keep thresholds in the rule's `threshold` field, not in prose.
