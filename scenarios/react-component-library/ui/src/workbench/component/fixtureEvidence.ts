import type { ComponentTestReport, ComponentTestResult } from "../../api/componentTests";
import { timestampToDate } from "../../lib/timestamp";
import { formatDay } from "../data";
import { asVerdict, verdictCount, verdictLabel, type Verdict } from "../verdicts";
import type { Translate } from "../translate";
import { parseFixtureChecks, type FixtureCheck, type FixtureChecks } from "./fixtureChecks";
import {
  environmentNote,
  type FixtureAlias,
  type FixtureEnvironmentReading,
} from "./fixtureEnvironment";

/**
 * The component scope of the evidence model: what the latest component test
 * says about every fixture of one version. The Go runner persists, per story,
 * one natural-size `fixture_checks` result plus one per measured viewport
 * width (`readingLabel` tells them apart), carrying the same payload the live
 * harness posts, so the rollup reads verdicts and recomputes nothing.
 */
export const FIXTURE_CHECKS_STAGE = "fixture_checks";
const FIXTURE_CHECKS_KIND = "fixture-checks";
const DECLARED_STAGE = "declared_behavior";

/** The verdicts a fixture is marked for in the bench: anything the test did not clear. */
export type FixtureFlag = Extract<Verdict, "warn" | "fail" | "unmeasured">;

/**
 * One option the contract claims draws the same as another, as tried: held
 * (it did), contradicted (it draws differently), or could not be tried.
 */
export interface AliasReading extends FixtureAlias {
  verdict: Verdict;
  /** Why it could not be tried, or why it was contradicted, as the harness named it. */
  reason: string;
}

/** One story read in a frame of one width: the width-dependent checks, and their worst verdict. */
export interface ResponsiveReading {
  verdict: Verdict;
  checks: FixtureCheck[];
}

/** What made a stored report stale, in the words the copy uses (one per `ReportStaleReason`). */
export type StaleReason = "source" | "measurement" | "policy" | "executor";

/**
 * Whether a stored report still describes what would run now. `unknown` is a
 * report the server could not compare against the current source (it said
 * not-comparable); a report that does not carry the field at all is read as
 * current, because only an explicit statement says otherwise.
 */
export type ReportCurrency = "current" | "stale" | "unknown";

const NOT_COMPARABLE = "REPORT_STALE_REASON_NOT_COMPARABLE";

const STALE_REASONS: Record<string, StaleReason> = {
  REPORT_STALE_REASON_SOURCE_CHANGED: "source",
  REPORT_STALE_REASON_MEASUREMENT_CHANGED: "measurement",
  REPORT_STALE_REASON_POLICY_CHANGED: "policy",
  REPORT_STALE_REASON_EXECUTOR_UNAVAILABLE: "executor",
};

/** What the server said about a report's currency; the one reading every surface uses. */
export function reportCurrency(report: ComponentTestReport): {
  currency: ReportCurrency;
  reason?: StaleReason;
} {
  if (report.current !== false) return { currency: "current" };
  if (report.staleReason === NOT_COMPARABLE) return { currency: "unknown" };
  return { currency: "stale", reason: STALE_REASONS[report.staleReason ?? ""] };
}

export interface FixtureRollup {
  /** False when no report for this version has run the fixture-checks stage. */
  checked: boolean;
  /** True when the reports could not be loaded, which is not the same as having none. */
  unavailable?: boolean;
  reportId?: string;
  testedAt?: Date;
  /** Whether the report still describes what would run now; see `ReportCurrency`. */
  currency: ReportCurrency;
  /** Which input moved, when the server said; absent for a report it could not explain. */
  staleReason?: StaleReason;
  /** The conditions the report's natural readings were measured under, when it recorded them. */
  environment?: FixtureEnvironmentReading;
  /** Per-story verdict for each declared story the report covers, keyed by story id. */
  stories: Record<string, Verdict>;
  counts: Record<Verdict, number>;
  /** Stories the report covers, including those whose checks do not apply. */
  total: number;
  /**
   * Readings the report took at fixed frame widths, per story: the worst of the
   * checks that depend on width (clip, contain). A separate answer to "does it
   * hold on a phone"; never summed into the story's own verdict above.
   */
  responsive: Record<string, Record<number, ResponsiveReading>>;
  /**
   * The reading taken with long unbroken text in every text node, per story:
   * clip and contain only. Its own answer to "does it hold up against content
   * that cannot wrap"; never summed into the story's verdict above.
   */
  stress: Record<string, ResponsiveReading>;
  /** The reading taken in a row that gives the story half its width, per story; answers only `words`. */
  squeeze: Record<string, ResponsiveReading>;
  /** What the report found when each option alias a story's contract claims was drawn, per story. */
  alias: Record<string, AliasReading[]>;
  /** Declared stories the report has no row for (added since it ran); not in `total`. */
  notInRun: readonly string[];
}

const EMPTY_COUNTS: Record<Verdict, number> = { pass: 0, warn: 0, fail: 0, na: 0, unmeasured: 0 };

export const UNCHECKED_ROLLUP: FixtureRollup = {
  checked: false,
  currency: "current",
  stories: {},
  counts: EMPTY_COUNTS,
  total: 0,
  notInRun: [],
  responsive: {},
  stress: {},
  squeeze: {},
  alias: {},
};

export const UNAVAILABLE_ROLLUP: FixtureRollup = { ...UNCHECKED_ROLLUP, unavailable: true };

/** The `fixture-checks` payload a persisted result carries, or null when it has none. */
export function persistedFixtureChecks(result: ComponentTestResult): FixtureChecks | null {
  const item = result.evidence?.find((entry) => entry.kind === FIXTURE_CHECKS_KIND);
  if (!item) return null;
  try {
    const parsed = JSON.parse(item.json) as { fixtureChecks?: unknown } | null;
    return parseFixtureChecks(parsed?.fixtureChecks);
  } catch {
    return null;
  }
}

/**
 * Which reading a persisted result is when it is not the fixture's natural one:
 * the frame width it was measured at, or the stress, squeezed or alias variant.
 * Null for the natural reading and for a row that cannot be read. Lists that
 * count rows use it so a variant is never summed into the natural count.
 */
export function readingLabel(result: ComponentTestResult): string | null {
  const checks = persistedFixtureChecks(result);
  switch (checks?.reading) {
    case "width":
      return `${checks.environment?.width}px`;
    case "stress":
    case "squeeze":
    case "alias":
      return checks.reading;
    default:
      return null;
  }
}

/**
 * The verdict of one persisted result, in the one vocabulary. A fixture row
 * carries the verdict the backend decided over its checks, and that is what is
 * shown; a row whose payload has none (a report from before it was carried) or
 * cannot be read is not-measured, so old evidence asks for a rerun instead of
 * reading as a pass. Every other stage records passed/failed/blocked, which
 * `asVerdict` maps (blocked is a check that should have run and did not).
 */
export function resultVerdict(result: ComponentTestResult): Verdict {
  if (result.stage === FIXTURE_CHECKS_STAGE) {
    const checks = persistedFixtureChecks(result);
    if (checks) return checks.verdict ?? "unmeasured";
    return result.verdict === "failed" ? "fail" : "unmeasured";
  }
  return asVerdict(result.verdict);
}

/**
 * A persisted story's verdict: its `fixture_checks` row's. A story that never
 * produced a row (it failed to render, or the executor was unavailable) takes
 * the verdict of its declared-behavior row: a failure stays a failure, and
 * anything else is a check that should have run and did not.
 */
function storyVerdict(
  fixtureRow: ComponentTestResult | undefined,
  declaredRow: ComponentTestResult | undefined,
): Verdict {
  if (fixtureRow) return resultVerdict(fixtureRow);
  return declaredRow?.verdict === "failed" ? "fail" : "unmeasured";
}

/** Checks a width reading keeps; the rest are properties of the fixture, read once at its natural size. */
const WIDTH_CHECKS = ["clip", "contain"];

/** The one check a squeezed reading answers. */
const SQUEEZE_CHECKS = ["words"];

/** The one check an alias reading answers. */
const ALIAS_CHECK = "alias";

/**
 * A story has one natural-size row, which is its reading, plus one row per
 * width it was also opened at, at most one stress row, at most one squeezed row
 * and one row per option alias its contract claims. Each row says which of
 * these it is (`reading`); nothing is inferred. A row whose payload cannot be
 * read, or names no known kind, is none of them: it stands in as the story's
 * reading only when no natural row exists, so it reads not-measured and can
 * neither pass nor hide the real one.
 */
function splitByReading(rows: readonly ComponentTestResult[]) {
  const natural = new Map<string, ComponentTestResult>();
  const unreadable = new Map<string, ComponentTestResult>();
  const responsive = new Map<string, Record<number, ResponsiveReading>>();
  const stress = new Map<string, ResponsiveReading>();
  const squeeze = new Map<string, ResponsiveReading>();
  const alias = new Map<string, AliasReading[]>();
  for (const row of rows) {
    const reading = persistedFixtureChecks(row);
    const keep = (kept: readonly string[]): ResponsiveReading => ({
      verdict: reading?.verdict ?? "unmeasured",
      checks: (reading?.checks ?? []).filter((check) => kept.includes(check.id)),
    });
    switch (reading?.reading) {
      case "natural":
        if (!natural.has(row.subject)) natural.set(row.subject, row);
        break;
      case "width":
        responsive.set(row.subject, {
          ...responsive.get(row.subject),
          [reading.environment?.width ?? 0]: keep(WIDTH_CHECKS),
        });
        break;
      case "stress":
        if (!stress.has(row.subject)) stress.set(row.subject, keep(WIDTH_CHECKS));
        break;
      case "squeeze":
        if (!squeeze.has(row.subject)) squeeze.set(row.subject, keep(SQUEEZE_CHECKS));
        break;
      case "alias": {
        const claimed = reading.environment?.alias;
        const check = reading.checks.find((entry) => entry.id === ALIAS_CHECK);
        if (claimed) {
          alias.set(row.subject, [
            ...(alias.get(row.subject) ?? []),
            { ...claimed, verdict: reading.verdict ?? "unmeasured", reason: check?.reason ?? "" },
          ]);
        }
        break;
      }
      default:
        if (!unreadable.has(row.subject)) unreadable.set(row.subject, row);
    }
  }
  for (const [subject, row] of unreadable) if (!natural.has(subject)) natural.set(subject, row);
  return { natural, responsive, stress, squeeze, alias };
}

function reportTime(report: ComponentTestReport): number {
  return timestampToDate(report.createdAt)?.getTime() ?? 0;
}

/**
 * Roll up the newest report for `version` over the stories that version
 * declares. A closure report also tests the dependencies, so only the root
 * asset's own results count. A report that never ran the stage reads as
 * unchecked rather than as zero failures. A declared story the report has
 * nothing about (added since it ran) is not in the count, but it is named
 * `notInRun` and reads not-measured per story so it cannot hide behind a clean
 * line. A row for a story that no longer exists is dropped.
 */
export function rollupFixtureEvidence(
  reports: readonly ComponentTestReport[],
  version: string,
  storyIds: readonly string[],
): FixtureRollup {
  const latest = reports
    .filter((report) => report.rootVersion === version)
    .sort((left, right) => reportTime(right) - reportTime(left))[0];
  if (!latest) return UNCHECKED_ROLLUP;

  const own = latest.results.filter(
    (result) =>
      result.assetLibraryId === latest.rootLibraryId && result.version === latest.rootVersion,
  );
  const fixtureRows = own.filter((result) => result.stage === FIXTURE_CHECKS_STAGE);
  if (fixtureRows.length === 0) return UNCHECKED_ROLLUP;
  const { natural, responsive, stress, squeeze, alias } = splitByReading(fixtureRows);
  const declaredRows = own.filter((result) => result.stage === DECLARED_STAGE);

  const stories: Record<string, Verdict> = {};
  const counts = { ...EMPTY_COUNTS };
  const notInRun: string[] = [];
  for (const storyId of storyIds) {
    const fixtureRow = natural.get(storyId);
    const declaredRow = declaredRows.find((result) => result.subject === storyId);
    if (!fixtureRow && !declaredRow) {
      stories[storyId] = "unmeasured";
      notInRun.push(storyId);
      continue;
    }
    const verdict = storyVerdict(fixtureRow, declaredRow);
    stories[storyId] = verdict;
    counts[verdict] += 1;
  }
  const { currency, reason } = reportCurrency(latest);
  const total = Object.keys(stories).length - notInRun.length;
  if (total === 0) return UNCHECKED_ROLLUP;
  return {
    checked: true,
    reportId: latest.id,
    testedAt: timestampToDate(latest.createdAt),
    currency,
    staleReason: reason,
    environment: [...natural.values()]
      .map((row) => persistedFixtureChecks(row)?.environment)
      .find((reading) => reading != null),
    stories,
    counts,
    total,
    notInRun,
    responsive: Object.fromEntries(
      storyIds.filter((id) => responsive.has(id)).map((id) => [id, responsive.get(id) ?? {}]),
    ),
    stress: Object.fromEntries(
      storyIds
        .filter((id) => stress.has(id))
        .map((id) => [id, stress.get(id) as ResponsiveReading]),
    ),
    alias: Object.fromEntries(
      storyIds.filter((id) => alias.has(id)).map((id) => [id, alias.get(id) as AliasReading[]]),
    ),
    squeeze: Object.fromEntries(
      storyIds
        .filter((id) => squeeze.has(id))
        .map((id) => [id, squeeze.get(id) as ResponsiveReading]),
    ),
  };
}

/**
 * What a flagged fixture is called: its verdict, except a fixture the last run
 * never saw, which the line counts separately and so is named the same way.
 */
export function flagLabel(rollup: FixtureRollup, storyId: string, t: Translate): string {
  return rollup.notInRun.includes(storyId)
    ? t("workbench.component.rollupNotInRunFlag", { defaultValue: "Not in last run" })
    : verdictLabel(rollup.stories[storyId] ?? "unmeasured", t);
}

/** Story ids with one of `verdicts`, worst first, then in declared order. */
export function failingStories(rollup: FixtureRollup, verdicts: readonly Verdict[]): string[] {
  return Object.entries(rollup.stories)
    .filter(([, verdict]) => verdicts.includes(verdict))
    .sort(([, left], [, right]) => verdicts.indexOf(left) - verdicts.indexOf(right))
    .map(([storyId]) => storyId);
}

/** The frame widths the report read, narrowest first. */
function readWidths(rollup: FixtureRollup): number[] {
  return [
    ...new Set(
      Object.values(rollup.responsive).flatMap((byWidth) => Object.keys(byWidth).map(Number)),
    ),
  ].sort((left, right) => left - right);
}

/**
 * `At 320 px: 5/6 pass · At 390 px: 6/6 pass`, or empty when the report took no
 * width readings. Fixtures narrower than the width (n/a) are not in the denominator.
 */
export function responsiveLine(rollup: FixtureRollup, t: Translate): string {
  return readWidths(rollup)
    .map((width) => {
      const verdicts = Object.values(rollup.responsive).flatMap((byWidth) =>
        byWidth[width] ? [byWidth[width].verdict] : [],
      );
      const applicable = verdicts.filter((verdict) => verdict !== "na");
      const pass = applicable.filter((verdict) => verdict === "pass").length;
      return applicable.length > 0
        ? t("workbench.component.responsiveWidth", {
            defaultValue: "At {{width}} px: {{pass}}/{{total}} pass",
            width,
            pass,
            total: applicable.length,
          })
        : t("workbench.component.responsiveWidthNa", {
            defaultValue: "At {{width}} px: n/a",
            width,
          });
    })
    .join(" · ");
}

/** Pass count over the readings that apply (n/a is not in the denominator); null when there are none to count. */
function applicableCounts(
  readings: Record<string, ResponsiveReading>,
): { pass: number; total: number } | null | "none" {
  if (Object.keys(readings).length === 0) return "none";
  const applicable = Object.values(readings)
    .map((reading) => reading.verdict)
    .filter((verdict) => verdict !== "na");
  if (applicable.length === 0) return null;
  return {
    pass: applicable.filter((verdict) => verdict === "pass").length,
    total: applicable.length,
  };
}

/** Stories whose reading failed, in declared order. */
function failedReadings(readings: Record<string, ResponsiveReading>): string[] {
  return Object.entries(readings)
    .filter(([, reading]) => reading.verdict === "fail")
    .map(([storyId]) => storyId);
}

/**
 * `Long unbroken text: 5/6 pass`, or empty when the report took no stress
 * readings. Fixtures with nothing to stress (n/a) are not in the denominator.
 */
export function stressLine(rollup: FixtureRollup, t: Translate): string {
  const counts = applicableCounts(rollup.stress);
  if (counts === "none") return "";
  if (counts === null) {
    return t("workbench.component.stressNa", { defaultValue: "Long unbroken text: n/a" });
  }
  return t("workbench.component.stressLine", {
    defaultValue: "Long unbroken text: {{pass}}/{{total}} pass",
    ...counts,
  });
}

/** Stories whose stress reading failed, in declared order. */
export function stressFailures(rollup: FixtureRollup): string[] {
  return failedReadings(rollup.stress);
}

/**
 * `In a row that gives it half its width: 5/6 pass`, or empty when the report
 * took no squeezed readings. Fixtures with no text (n/a) are not counted.
 */
export function squeezeLine(rollup: FixtureRollup, t: Translate): string {
  const counts = applicableCounts(rollup.squeeze);
  if (counts === "none") return "";
  if (counts === null) {
    return t("workbench.component.squeezeNa", {
      defaultValue: "In a row that gives it half its width: n/a",
    });
  }
  return t("workbench.component.squeezeLine", {
    defaultValue: "In a row that gives it half its width: {{pass}}/{{total}} pass",
    ...counts,
  });
}

/** Stories whose words split in the squeezed row, in declared order. */
export function squeezeFailures(rollup: FixtureRollup): string[] {
  return failedReadings(rollup.squeeze);
}

/**
 * `Claimed-same options: 3 held · 1 contradicted · 1 could not be tried`, or
 * empty when the report tried none. Each is a claim in the story contract that
 * one option draws the same as another; contradicted is the one that matters.
 */
export function aliasLine(rollup: FixtureRollup, t: Translate): string {
  const all = Object.values(rollup.alias).flat();
  if (all.length === 0) return "";
  const tally = {
    held: all.filter((entry) => entry.verdict === "pass").length,
    contradicted: all.filter((entry) => entry.verdict === "fail").length,
    untried: all.filter((entry) => entry.verdict !== "pass" && entry.verdict !== "fail").length,
  };
  const parts = [
    t("workbench.component.aliasHeld", { defaultValue: "{{count}} held", count: tally.held }),
  ];
  if (tally.contradicted > 0) {
    parts.push(
      t("workbench.component.aliasContradicted", {
        defaultValue: "{{count}} contradicted",
        count: tally.contradicted,
      }),
    );
  }
  if (tally.untried > 0) {
    parts.push(
      t("workbench.component.aliasUntried", {
        defaultValue: "{{count}} could not be tried",
        count: tally.untried,
      }),
    );
  }
  return t("workbench.component.aliasLine", {
    defaultValue: "Claimed-same options: {{parts}}",
    parts: parts.join(" · "),
  });
}

/** Stories with an alias the report contradicted, in declared order. */
export function aliasContradictions(rollup: FixtureRollup): string[] {
  return Object.entries(rollup.alias)
    .filter(([, readings]) => readings.some((entry) => entry.verdict === "fail"))
    .map(([storyId]) => storyId);
}

/** The one phrase for the widths a story breaks at, on the bench tile and in the rollup list. */
export function widthFailureText(widths: number[], t: Translate): string {
  return t("workbench.component.failsAtWidths", {
    defaultValue: "Fails at {{widths}} px",
    widths: widths.join(", "),
  });
}

/** The widths one story fails at, narrowest first; empty when it holds at every width read. */
export function failingWidths(rollup: FixtureRollup, storyId: string): number[] {
  return Object.entries(rollup.responsive[storyId] ?? {})
    .filter(([, reading]) => reading.verdict === "fail")
    .map(([width]) => Number(width))
    .sort((left, right) => left - right);
}

/** Stories that fail at one or more widths, with those widths, in declared order. */
export function responsiveFailures(
  rollup: FixtureRollup,
): Array<{ storyId: string; widths: number[] }> {
  return Object.keys(rollup.responsive).flatMap((storyId) => {
    const widths = failingWidths(rollup, storyId);
    return widths.length > 0 ? [{ storyId, widths }] : [];
  });
}

/**
 * `14/15 pass · 1 fail · 2 n/a · tested 26 Nov`. Zero counts stay out; n/a is not
 * in the denominator. A report that is out of date, or that could not be
 * compared to the current source, leads with that and offers its counts as
 * what the last run said, never as the standing answer.
 */
export function rollupLine(rollup: FixtureRollup, t: Translate): string {
  if (rollup.unavailable) {
    return t("workbench.component.rollupUnavailable", {
      defaultValue: "Test reports could not be loaded.",
    });
  }
  if (!rollup.checked) {
    return t("workbench.component.rollupUnchecked", {
      defaultValue: "Not checked yet.",
    });
  }
  const { counts, total } = rollup;
  // A fixture the checks do not apply to is neither a pass nor a miss.
  const applicable = total - counts.na;
  const parts =
    applicable > 0
      ? [
          t("workbench.component.rollupPass", {
            defaultValue: "{{pass}}/{{total}} pass",
            pass: counts.pass,
            total: applicable,
          }),
        ]
      : [];
  for (const verdict of ["warn", "fail", "unmeasured", "na"] as const) {
    if (counts[verdict] > 0) parts.push(verdictCount(verdict, counts[verdict], t));
  }
  if (rollup.notInRun.length > 0) {
    parts.push(
      t("workbench.component.rollupNotInRun", {
        defaultValue: "{{count}} fixtures not in last run",
        count: rollup.notInRun.length,
      }),
    );
  }
  if (rollup.testedAt && !Number.isNaN(rollup.testedAt.getTime())) {
    parts.push(
      t("workbench.component.rollupTested", {
        defaultValue: "tested {{date}}",
        date: formatDay(rollup.testedAt),
      }),
    );
  }
  const conditions = environmentNote(rollup.environment, t);
  if (conditions) parts.push(conditions);
  const summary = parts.join(" · ");
  if (rollup.currency === "current") return summary;
  return [
    rollup.currency === "unknown" ? unknownCurrencyLine(t) : staleLine(rollup.staleReason, t),
    t("workbench.component.rollupLastRun", { defaultValue: "last run {{summary}}", summary }),
  ].join(" · ");
}

/** What a report says when the server could not compare it to the current source. */
export function unknownCurrencyLine(t: Translate): string {
  return t("workbench.component.rollupCurrencyUnknown", {
    defaultValue: "could not be compared to the current source, run the tests again",
  });
}

/** What a stale report says, naming the input that moved when the server did. */
export function staleLine(reason: StaleReason | undefined, t: Translate): string {
  switch (reason) {
    case "source":
      return t("workbench.component.rollupStaleSource", {
        defaultValue: "out of date: the component changed since this run, run the tests again",
      });
    case "measurement":
      return t("workbench.component.rollupStaleMeasurement", {
        defaultValue:
          "out of date: the measuring rules changed since this run, run the tests again",
      });
    case "policy":
      return t("workbench.component.rollupStalePolicy", {
        defaultValue: "out of date: the test policy changed since this run, run the tests again",
      });
    case "executor":
      return t("workbench.component.rollupStaleExecutor", {
        defaultValue:
          "out of date: the test runner was unavailable for this run, run the tests again",
      });
    default:
      return t("workbench.component.rollupStale", {
        defaultValue: "out of date, run the tests again",
      });
  }
}
