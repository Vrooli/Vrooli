import type { Translate } from "../translate";
import type { Verdict } from "../verdicts";
import { overflowAt } from "./instruments";
import type { SlotBox, SlotRoleMatch } from "./placement";
import { REFERENCE_WIDTHS } from "./viewports";

/**
 * The checks only the in-context view can answer: where the component was
 * placed, how the page around it behaves, and what a person judges by eye.
 * They are built from measurements, never from the template's promises: an
 * instrument that has not run, or whose reading is implausible, leaves its row
 * unmeasured rather than showing a pass.
 *
 * Component fit (size, touch, contrast, clip, contain) is not built here. The
 * preview harness measures it per fixture and `fixtureChecks.ts` renders it
 * for both tabs, so no threshold lives in this file.
 */

/** Component fit, where it was placed, the page's own health, and human judgement. */
export type ContextCheckGroup =
  | "fit"
  | "placement"
  | "page"
  | "human"
  | "info"
  /** What the last component test read at narrower frame widths; not a live check. */
  | "responsive"
  /** What the last component test read with long unbroken text in every text node. */
  | "stress"
  /** What the last component test read in a row that gives the fixture half its width. */
  | "squeeze"
  /** What the last component test found when each option alias the contract claims was drawn. */
  | "alias";

export interface ContextCheckRow {
  id: string;
  label: string;
  detail: string;
  verdict: Verdict;
  /** Squint is a human instrument and is excluded from the pass ratio. */
  scored: boolean;
  group: ContextCheckGroup;
  /** A short form for the header line, on the rows that qualify every other verdict. */
  summary?: string;
}

export interface ContextFacts {
  slot:
    | {
        label: string;
        /** Absent when the template authors a slot without a role. */
        role: string | undefined;
        /** Empty when the template declares no accepted kinds. */
        accepts: string[];
        compatible: boolean;
        roleMatch: SlotRoleMatch;
        box: SlotBox;
      }
    | undefined;
  component: { kind: string; size: SlotBox };
  /**
   * One row per measured page-only probe. A pass needs all three reference
   * widths and their measured `scrollWidth`; a row without it was not measured.
   */
  overflow: Array<{ width: number; scrollWidth?: number }>;
  safeArea: {
    on: boolean;
    /** Space from the frame top to the highest painted content; null when nothing painted. */
    top: number | null;
    /** Space from the lowest painted content to the bottom edge; null when nothing painted. */
    gap: number | null;
    height: number;
    safeTop: number;
    safeBottom: number;
  } | null;
  squint: { on: boolean };
}

type SafeAreaFacts = NonNullable<ContextFacts["safeArea"]>;

/** The safe-area reading with every figure present and sane, or null when it cannot be scored. */
function plausibleSafeArea(
  safe: ContextFacts["safeArea"],
): (SafeAreaFacts & { top: number; gap: number }) | null {
  if (!safe || !safe.on || safe.top === null || safe.gap === null) return null;
  const { top, gap } = safe;
  const sane =
    Number.isFinite(top) &&
    top >= 0 &&
    safe.height > 0 &&
    Number.isFinite(gap) &&
    Number.isFinite(safe.safeTop) &&
    Number.isFinite(safe.safeBottom);
  return sane ? { ...safe, top, gap } : null;
}

function isMeasurableOverflow(row: {
  width: number;
  scrollWidth?: number;
}): row is { width: number; scrollWidth: number } {
  return (
    Number.isFinite(row.width) &&
    row.width > 0 &&
    row.scrollWidth !== undefined &&
    Number.isFinite(row.scrollWidth) &&
    // A zero scrollWidth means the probe never laid out; that is not a
    // measurement that can prove the absence of overflow.
    row.scrollWidth > 0
  );
}

/** Whether a measured row overflows its page width; the one rule is `overflowAt`. */
function overflowOf(row: { width: number; scrollWidth: number }): boolean {
  return overflowAt(row.width, row.scrollWidth);
}

export function buildContextChecks(facts: ContextFacts, t: Translate): ContextCheckRow[] {
  const rows: ContextCheckRow[] = [];
  const openRole = t("workbench.component.ctxRoleOpen", { defaultValue: "open" });
  const anyKind = t("workbench.component.ctxCheckSlotOpen", { defaultValue: "anything" });

  // 1 · slot accepts the component. A slot only proves compatibility when it
  // declares both the role it plays and the kinds it accepts; an untyped slot
  // ("open") is usable but unproven, so it warns instead of passing.
  if (!facts.slot) {
    rows.push({
      id: "slot",
      label: t("workbench.component.ctxCheckSlot", { defaultValue: "Slot accepts this component" }),
      detail: t("workbench.component.ctxCheckSlotMissing", {
        defaultValue: "This page declares no component slot, so nothing was placed.",
      }),
      verdict: "fail",
      scored: true,
      group: "placement",
    });
  } else {
    const declared = Boolean(facts.slot.role) && facts.slot.accepts.length > 0;
    const size = `${facts.component.size.w} × ${facts.component.size.h}`;
    const detail = !declared
      ? t("workbench.component.ctxCheckSlotUndeclared", {
          defaultValue:
            "{{role}} slot declares {{accepts}}; add a role and accepted kinds to prove the match.",
          role: facts.slot.role ?? openRole,
          accepts: facts.slot.accepts.join(", ") || anyKind,
        })
      : facts.slot.roleMatch === "exact"
        ? t("workbench.component.ctxCheckSlotOk", {
            defaultValue: "{{role}} slot names {{kind}} · {{size}} fits {{slotWidth}} px",
            role: facts.slot.role ?? openRole,
            kind: facts.component.kind,
            size,
            slotWidth: facts.slot.box.w,
          })
        : facts.slot.roleMatch === "accepted"
          ? t("workbench.component.ctxCheckSlotAccepted", {
              defaultValue: "Slot role is {{role}}; it accepts {{kind}} by kind.",
              role: facts.slot.role ?? openRole,
              kind: facts.component.kind,
            })
          : facts.slot.roleMatch === "family"
            ? t("workbench.component.ctxCheckSlotFamily", {
                defaultValue:
                  "{{role}} is a related region for {{kind}} · {{size}} fits {{slotWidth}} px.",
                role: facts.slot.role ?? openRole,
                kind: facts.component.kind,
                size,
                slotWidth: facts.slot.box.w,
              })
            : facts.slot.roleMatch === "role-only"
              ? t("workbench.component.ctxCheckSlotRoleOnly", {
                  defaultValue:
                    "{{role}} slot declares no accepted kinds · {{size}} fits {{slotWidth}} px, so the match is unproven.",
                  role: facts.slot.role ?? openRole,
                  size,
                  slotWidth: facts.slot.box.w,
                })
              : t("workbench.component.ctxCheckSlotMismatch", {
                  defaultValue:
                    "{{role}} slot accepts {{accepts}}; {{kind}} is not declared compatible",
                  role: facts.slot.role ?? openRole,
                  accepts: facts.slot.accepts.join(", ") || anyKind,
                  kind: facts.component.kind,
                });
    rows.push({
      id: "slot",
      label: t("workbench.component.ctxCheckSlot", { defaultValue: "Slot accepts this component" }),
      detail,
      verdict: !declared
        ? "warn"
        : facts.slot.compatible &&
            (facts.slot.roleMatch === "exact" || facts.slot.roleMatch === "family")
          ? "pass"
          : "warn",
      scored: true,
      group: "placement",
    });
  }

  // 2 · no horizontal overflow, measured at the three reference widths. Every
  // width needs a real `scrollWidth`; a partial or unreadable scan is
  // unmeasured, never a pass.
  const measured = REFERENCE_WIDTHS.flatMap((width) => {
    const row = facts.overflow.find((entry) => entry.width === width);
    return row && isMeasurableOverflow(row) ? [{ width, scrollWidth: row.scrollWidth }] : [];
  });
  const offenders = measured.filter((row) => overflowOf(row));
  rows.push({
    id: "overflow",
    label: t("workbench.component.ctxCheckOverflow", { defaultValue: "No horizontal overflow" }),
    detail:
      measured.length < REFERENCE_WIDTHS.length
        ? t("workbench.component.ctxCheckOverflowPending", {
            defaultValue: "Measuring {{widths}}…",
            widths: REFERENCE_WIDTHS.map((width) => `${width} px`).join(", "),
          })
        : t("workbench.component.ctxCheckOverflowDetail", {
            defaultValue: "Measured at {{widths}}",
            widths: measured
              .map((row) => `${row.width} ${overflowOf(row) ? "✗" : "✓"}`)
              .join(" · "),
          }),
    verdict:
      measured.length < REFERENCE_WIDTHS.length
        ? "unmeasured"
        : offenders.length > 0
          ? "fail"
          : "pass",
    scored: true,
    group: "page",
  });

  // 3 · safe area, measured by the Guides instrument from where the painted
  // content sits at both edges. A reading with a zero height, a negative offset
  // or no painted content is not a layout.
  const safe = facts.safeArea;
  const reading = plausibleSafeArea(safe);
  const safeOk =
    reading !== null && reading.top >= reading.safeTop - 1 && reading.gap >= reading.safeBottom - 1;
  rows.push({
    id: "safeArea",
    label: t("workbench.component.ctxCheckSafeArea", {
      defaultValue: "Content respects the safe area",
    }),
    detail:
      !safe || !safe.on
        ? t("workbench.component.ctxCheckSafeAreaOff", {
            defaultValue: "Turn on Guides to measure the safe area and thumb zone.",
          })
        : !reading
          ? t("workbench.component.ctxCheckSafeAreaInvalid", {
              defaultValue: "The safe-area reading was incomplete, so it was not scored.",
            })
          : t("workbench.component.ctxCheckSafeAreaDetail", {
              defaultValue:
                "Content starts {{top}} px (safe {{safeTop}}) · {{gap}} px inset above the edge (safe {{safeBottom}})",
              top: Math.round(reading.top),
              safeTop: Math.round(reading.safeTop),
              gap: Math.round(reading.gap),
              safeBottom: Math.round(reading.safeBottom),
            }),
    verdict: !reading ? "unmeasured" : safeOk ? "pass" : "warn",
    scored: true,
    group: "page",
  });

  // 4 · squint preview is human judgement, not a computed verdict. It uses the
  // same vocabulary as every other check: no capture, so unmeasured. Turning
  // blur on must never move this row out of unmeasured.
  rows.push({
    id: "squint",
    label: t("workbench.component.ctxCheckSquint", { defaultValue: "Squint preview" }),
    detail: facts.squint.on
      ? t("workbench.component.ctxCheckSquintOn", {
          defaultValue:
            "Blur is applied. Judging hierarchy by eye is the point; nothing is measured or scored.",
        })
      : t("workbench.component.ctxCheckSquintOff", {
          defaultValue:
            "Raise Blur under Environment to check hierarchy at a distance. Nothing is measured or scored.",
        }),
    verdict: "unmeasured",
    scored: false,
    group: "human",
  });

  return rows;
}

export interface CheckSummary {
  pass: number;
  warn: number;
  fail: number;
  unmeasured: number;
}

function scoredRows(rows: readonly ContextCheckRow[], group: ContextCheckGroup) {
  return rows.filter((row) => row.group === group && row.scored);
}

/**
 * Counts one scope. Not-applicable rows are not results and are left out, and
 * info and human rows are never scored.
 */
export function summarizeCheckRows(
  rows: readonly ContextCheckRow[],
  group: ContextCheckGroup = "fit",
): CheckSummary {
  const scoped = scoredRows(rows, group);
  const count = (verdict: ContextCheckRow["verdict"]) =>
    scoped.filter((row) => row.verdict === verdict).length;
  return {
    pass: count("pass"),
    warn: count("warn"),
    fail: count("fail"),
    unmeasured: count("unmeasured"),
  };
}

/**
 * Rows in a scope that need attention. The header and the disclosure both
 * ask this one question, so their counts cannot drift.
 */
export function issueCount(rows: readonly ContextCheckRow[], group: ContextCheckGroup): number {
  const { warn, fail } = summarizeCheckRows(rows, group);
  return warn + fail;
}
