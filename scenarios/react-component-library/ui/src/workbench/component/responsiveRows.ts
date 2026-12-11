import type { Translate } from "../translate";
import type { ContextCheckRow } from "./contextChecks";
import { copyFor } from "./fixtureCheckCopy";
import type { FixtureRollup, ResponsiveReading } from "./fixtureEvidence";

/**
 * The per-width rows for one fixture, from the latest component test: "At
 * 320 px: Text is not clipped". They are persisted readings, not live checks,
 * so they sit in their own group and never count toward the fit summary. A
 * width the fixture is narrower than has nothing to say and is left out.
 */
function readingRows(
  reading: ResponsiveReading,
  idPrefix: string,
  label: (check: string) => string,
  group: ContextCheckRow["group"],
  t: Translate,
): ContextCheckRow[] {
  return reading.checks
    .filter((check) => check.verdict !== "na")
    .map((check): ContextCheckRow => {
      const copy = copyFor(check);
      const timedOut = check.reason === "width-probe-timeout";
      return {
        id: `${idPrefix}-${check.id}`,
        label: label(
          t(copy.label.key, { defaultValue: copy.label.fallback, ...copy.label.values }),
        ),
        detail: timedOut
          ? t("workbench.component.responsiveTimeout", {
              defaultValue: "The frame did not answer in time at this width.",
            })
          : t(copy.detail.key, { defaultValue: copy.detail.fallback, ...copy.detail.values }),
        verdict: check.verdict,
        scored: false,
        group,
      };
    });
}

/**
 * The rows for the stress reading of one fixture: "Long unbroken text · Text is
 * not clipped". Like the width rows they are persisted, never live, and never
 * count toward the fit summary.
 */
export function stressRows(
  rollup: FixtureRollup,
  storyId: string,
  t: Translate,
): ContextCheckRow[] {
  const reading = rollup.stress[storyId];
  return reading
    ? readingRows(
        reading,
        "stress",
        (check) =>
          t("workbench.component.stressRowLabel", {
            defaultValue: "Long unbroken text · {{check}}",
            check,
          }),
        "stress",
        t,
      )
    : [];
}

/** The squeezed-row reading of one fixture: "In a half-width row · Words stay whole". Persisted, never live, never in the fit summary. */
export function squeezeRows(
  rollup: FixtureRollup,
  storyId: string,
  t: Translate,
): ContextCheckRow[] {
  const reading = rollup.squeeze[storyId];
  return reading
    ? readingRows(
        reading,
        "squeeze",
        (check) =>
          t("workbench.component.squeezeRowLabel", {
            defaultValue: "In a half-width row · {{check}}",
            check,
          }),
        "squeeze",
        t,
      )
    : [];
}

export function responsiveRows(
  rollup: FixtureRollup,
  storyId: string,
  t: Translate,
): ContextCheckRow[] {
  const byWidth = rollup.responsive[storyId] ?? {};
  return Object.keys(byWidth)
    .map(Number)
    .sort((left, right) => left - right)
    .flatMap((width) =>
      readingRows(
        byWidth[width] ?? { verdict: "na", checks: [] },
        `width-${width}`,
        (check) =>
          t("workbench.component.responsiveRowLabel", {
            defaultValue: "At {{width}} px · {{check}}",
            width,
            check,
          }),
        "responsive",
        t,
      ),
    );
}

/** Why an alias could not be tried, in the harness's reasons. */
function untriedDetail(reason: string, t: Translate): string {
  switch (reason) {
    case "render-failed":
      return t("workbench.component.aliasUntriedRender", {
        defaultValue: "Couldn't try: the fixture failed to render with this option.",
      });
    case "unstable-render":
      return t("workbench.component.aliasUntriedUnstable", {
        defaultValue:
          "Couldn't try: the drawing kept changing, so two draws could not be compared.",
      });
    default:
      return t("workbench.component.aliasDetailUntried", { defaultValue: "Couldn't try." });
  }
}

/**
 * The option aliases the story's contract claims, one row each: "tone primary,
 * claimed same as default: Held". Persisted, never live, never in the fit
 * summary. A claim that does not apply (n/a) has nothing to say and is left out.
 */
export function aliasRows(rollup: FixtureRollup, storyId: string, t: Translate): ContextCheckRow[] {
  return (rollup.alias[storyId] ?? [])
    .filter((entry) => entry.verdict !== "na")
    .map((entry): ContextCheckRow => {
      const detail =
        entry.verdict === "pass"
          ? t("workbench.component.aliasDetailHeld", {
              defaultValue: "Held: it draws the same as {{sameAs}}.",
              sameAs: entry.sameAs,
            })
          : entry.verdict === "fail"
            ? t("workbench.component.aliasDetailContradicted", {
                defaultValue: "Contradicted: it draws differently from {{sameAs}}.",
                sameAs: entry.sameAs,
              })
            : untriedDetail(entry.reason, t);
      return {
        id: `alias-${entry.prop}-${entry.option}`,
        label: t("workbench.component.aliasRowLabel", {
          defaultValue: "{{prop}} {{option}}, claimed same as {{sameAs}}",
          prop: entry.prop,
          option: entry.option,
          sameAs: entry.sameAs,
        }),
        detail,
        verdict: entry.verdict,
        scored: false,
        group: "alias",
      };
    });
}
