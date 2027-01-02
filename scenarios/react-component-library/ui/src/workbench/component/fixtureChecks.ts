import { asVerdict, type Verdict } from "../verdicts";
import type { Translate } from "../translate";
import type { ContextCheckRow } from "./contextChecks";
import type { PreviewEnvironment } from "./previewEnvironment";
import { finite, record, text } from "./fixtureValue";
import {
  environmentRow,
  parseFixtureEnvironment,
  type FixtureEnvironmentReading,
} from "./fixtureEnvironment";
import {
  FIXTURE_CHECK_COPY,
  FIXTURE_CHECK_CORE_IDS,
  FIXTURE_CHECK_IDS,
  FIXTURE_CHECK_OPTIONAL_IDS,
} from "./fixtureCheckRules.generated";
import type { FixtureCheckId } from "./fixtureCheckRules.generated";
export type { FixtureCheckId } from "./fixtureCheckRules.generated";

/**
 * What the preview harness measured about one rendered fixture.
 *
 * The shared design-rule registry owns ids, order and threshold metadata; the
 * harness measures the rendered facts and emits `rcl-fixture-checks/v2`. The same
 * payload arrives live over `postMessage` and, after a component test, inside
 * persisted report evidence, so this module is the one parser and the one place
 * the rows' copy lives. It decides nothing: a verdict is read, never computed.
 */
export const FIXTURE_CHECKS_SCHEMA = "rcl-fixture-checks/v2";

/**
 * What a reading is of, stated by the harness on every reading: the fixture at
 * its natural size, in a frame of one width, with long unbroken text, in a row
 * that squeezes it, or with one declared option alias. It is the only way to
 * tell them apart; nothing is inferred from the environment, and a reading that
 * names none of these is not readable.
 */
export type ReadingKind = "natural" | "width" | "stress" | "squeeze" | "alias";

const READING_KINDS: readonly ReadingKind[] = ["natural", "width", "stress", "squeeze", "alias"];

/** Generated checks that every fixture report must answer. */
const CORE_CHECKS: readonly FixtureCheckId[] = FIXTURE_CHECK_CORE_IDS;

/** Conditional checks appear only when the report includes them. */
const OPTIONAL_CHECKS: readonly FixtureCheckId[] = FIXTURE_CHECK_OPTIONAL_IDS;

export interface FixtureCheck {
  id: string;
  verdict: Verdict;
  /** The harness's name for why a check did not run or apply (`no-text`, `no-stage`…). */
  reason: string;
  value: Record<string, unknown>;
}

interface Phrase {
  key: string;
  fallback: string;
  values?: Record<string, unknown>;
}

interface Copy {
  label: Phrase;
  detail: Phrase;
}

type CopyCase = {
  verdict: string | null;
  reason?: string;
  notVerdict?: string;
  conditions?: Readonly<Record<string, unknown>>;
  key: string;
  fallback: string;
  values?: Record<string, { field: string; format?: string }>;
};

type RuleCopy = {
  labelKey: string;
  label: string;
  labelWhenPresent?: { field: string; key: string; fallback: string; valueName: string };
  detailKey: string;
  detail: string;
  details?: readonly CopyCase[];
};

function copyCaseMatches(entry: CopyCase, check: FixtureCheck): boolean {
  if (entry.verdict && entry.verdict !== check.verdict) return false;
  if (entry.reason && entry.reason !== check.reason) return false;
  if (entry.notVerdict && entry.notVerdict === check.verdict) return false;
  for (const [field, condition] of Object.entries(entry.conditions ?? {})) {
    const value = check.value[field];
    if (condition && typeof condition === "object" && !Array.isArray(condition)) {
      const rule = condition as Record<string, unknown>;
      if (rule.exists === true && value === undefined) return false;
      if (typeof rule.gt === "number") {
        const number = finite(value);
        if (number === undefined || number <= rule.gt) return false;
      }
    } else if (!Object.is(value, condition)) {
      return false;
    }
  }
  return true;
}

function copyValues(check: FixtureCheck, fields: CopyCase["values"]): Record<string, unknown> {
  const values: Record<string, unknown> = {};
  for (const [name, mapping] of Object.entries(fields ?? {})) {
    const value = check.value[mapping.field];
    switch (mapping.format) {
      case "oneDecimal":
        values[name] = (finite(value) ?? 0).toFixed(1);
        break;
      case "round":
        values[name] = Math.round(finite(value) ?? 0);
        break;
      case "list":
        values[name] = Array.isArray(value)
          ? value.filter((item): item is string => typeof item === "string").join(" · ")
          : "";
        break;
      default:
        values[name] = typeof value === "string" || typeof value === "number" ? value : 0;
    }
  }
  return values;
}

/** Rule records own the verdict and reason copy; the workbench only selects a matching case. */
export function copyFor(check: FixtureCheck): Copy {
  const knownId = FIXTURE_CHECK_IDS.find((id) => id === check.id);
  const ruleCopy = knownId ? (FIXTURE_CHECK_COPY[knownId] as RuleCopy) : undefined;
  if (!ruleCopy) {
    const unreported = check.reason === "no-stage"
      ? { key: "workbench.component.fitDetailNoStage", fallback: "Nothing was rendered to measure." }
      : { key: "workbench.component.fitDetailUnreported", fallback: "The preview harness did not report this check." };
    return {
      label: { key: "workbench.component.fitLabelOther", fallback: "{{id}}", values: { id: check.id } },
      detail: check.verdict === "pass" || check.verdict === "na"
        ? { key: "workbench.component.fitDetailOtherOk", fallback: "Nothing to flag." }
        : check.verdict === "unmeasured"
          ? unreported
          : { key: "workbench.component.fitDetailOtherFlag", fallback: "The harness flagged this check." },
    };
  }
  const variant = ruleCopy.labelWhenPresent;
  const labelValue = variant ? check.value[variant.field] : undefined;
  const label = variant && labelValue !== undefined && labelValue !== null
    ? { key: variant.key, fallback: variant.fallback, values: { [variant.valueName]: labelValue } }
    : { key: ruleCopy.labelKey, fallback: ruleCopy.label };
  const selected = ruleCopy.details?.find((entry) => copyCaseMatches(entry, check));
  const detail = selected
    ? { key: selected.key, fallback: selected.fallback, values: copyValues(check, selected.values) }
    : { key: ruleCopy.detailKey, fallback: ruleCopy.detail };
  return { label, detail };
}

export interface FixtureTypography {
  fontFamily: string;
  fontSize: string;
}

export interface FixtureChecks {
  /** What this reading is of; see `ReadingKind`. */
  reading: ReadingKind;
  subject: { width: number; height: number } | null;
  typography: FixtureTypography | null;
  checks: FixtureCheck[];
  /** The conditions the facts were measured under, when the harness said. */
  environment: FixtureEnvironmentReading | null;
  /**
   * The reading's own verdict, decided once by the backend over every check in
   * the payload. The UI displays it and never derives one from `checks`; absent
   * (a report from before the backend carried it) is null, which reads as
   * not-measured.
   */
  verdict: Verdict | null;
}

function shortFontFamily(value: string): string {
  return value.split(",")[0]?.replace(/["']/g, "").trim() || value;
}

function parseCheck(value: unknown): FixtureCheck | null {
  const entry = record(value);
  const id = text(entry?.id);
  if (!entry || !id) return null;
  return {
    id,
    // An unknown verdict string is an unmeasured check, never a pass.
    verdict: asVerdict(typeof entry.verdict === "string" ? entry.verdict : ""),
    reason: text(entry.reason) ?? "",
    value: record(entry.value) ?? {},
  };
}

/**
 * Messages cross an iframe boundary and reports cross the network, so every
 * field is checked. A payload that is not exactly this schema is unmeasured
 * (null); it can never read as a pass.
 */
export function parseFixtureChecks(value: unknown): FixtureChecks | null {
  const root = record(value);
  if (!root || root.schema !== FIXTURE_CHECKS_SCHEMA || !Array.isArray(root.checks)) return null;

  const reading = READING_KINDS.find((kind) => kind === root.reading);
  if (!reading) return null;
  const environment = parseFixtureEnvironment(root.environment);
  // A kind that names what it measured must say it: a width reading with no
  // width, or an alias reading with no alias, describes nothing.
  if (reading === "width" && !environment?.width) return null;
  if (reading === "alias" && !environment?.alias) return null;

  const checks: FixtureCheck[] = [];
  for (const entry of root.checks) {
    const check = parseCheck(entry);
    if (check && !checks.some((existing) => existing.id === check.id)) checks.push(check);
  }

  const subject = record(root.subject);
  const width = finite(subject?.width);
  const height = finite(subject?.height);
  const type = record(root.typography);
  const fontFamily = text(type?.fontFamily);
  const fontSize = text(type?.fontSize);

  return {
    reading,
    subject: width !== undefined && height !== undefined ? { width, height } : null,
    typography:
      fontFamily && fontSize ? { fontFamily, fontSize } : null,
    checks,
    environment,
    verdict: typeof root.verdict === "string" ? asVerdict(root.verdict) : null,
  };
}

/** A box in the fixture's own pixels, measured from the subject's top-left corner. */
export interface SubjectBox {
  x: number;
  y: number;
  width: number;
  height: number;
}

/** The harness caps the list; a longer one is not trusted past the same bound. */
const MAX_TARGET_BOXES = 12;

/**
 * The undersized touch targets the harness reported, as boxes relative to the
 * subject. This is the only source for the targets outline: the harness judged
 * the target, so the overlay draws its answer and holds no threshold of its
 * own. Empty when the harness reported none (older harness, no reading yet).
 */
export function smallTargetsOf(reading: FixtureReading): SubjectBox[] {
  const list = reading?.checks.find((check) => check.id === "touch")?.value.targets;
  if (!Array.isArray(list)) return [];
  const boxes: SubjectBox[] = [];
  for (const entry of list.slice(0, MAX_TARGET_BOXES)) {
    if (Array.isArray(entry)) {
      const [x, y, width, height] = entry.map(finite);
      if (x !== undefined && y !== undefined && width !== undefined && height !== undefined && width > 0 && height > 0) {
        boxes.push({ x, y, width, height });
      }
      continue;
    }
    const box = record(entry);
    const x = finite(box?.x);
    const y = finite(box?.y);
    const width = finite(box?.width);
    const height = finite(box?.height);
    if (x === undefined || y === undefined || !width || !height || width < 0 || height < 0)
      continue;
    boxes.push({ x, y, width, height });
  }
  return boxes;
}

/**
 * `undefined` — the frame has not reported yet.
 * `null`      — it reported something unreadable (unmeasured, not a pass).
 */
export type FixtureReading = FixtureChecks | null | undefined;

/**
 * The component-fit rows for one fixture, shared by Fixtures and In context.
 *
 * Rows come from the harness's verdicts in a fixed order; a check the payload
 * left out is shown unmeasured rather than skipped. `render` is only worth a
 * row when it is not a plain pass, and the type sample is a footnote that
 * exists only when there is readable text to describe.
 */
export function buildFitRows(
  reading: FixtureReading,
  t: Translate,
  requested?: PreviewEnvironment,
): ContextCheckRow[] {
  if (reading === undefined) return [];
  const byId = new Map((reading?.checks ?? []).map((check) => [check.id, check]));
  const rows: ContextCheckRow[] = [];

  const known = new Set<string>([...CORE_CHECKS, ...OPTIONAL_CHECKS]);
  const core = new Set<string>(CORE_CHECKS);
  const unknown = (reading?.checks ?? [])
    .map((check) => check.id)
    .filter((id) => !known.has(id));
  for (const id of [...CORE_CHECKS, ...OPTIONAL_CHECKS, ...unknown]) {
    if (!byId.has(id) && !core.has(id)) continue;
    const check: FixtureCheck = byId.get(id) ?? {
      id,
      verdict: "unmeasured",
      reason: "",
      value: {},
    };
    if (id === "render" && (check.verdict === "pass" || !byId.has(id))) continue;
    const copy = copyFor(check);
    rows.push({
      id,
      label: t(copy.label.key, { defaultValue: copy.label.fallback, ...copy.label.values }),
      detail: t(copy.detail.key, { defaultValue: copy.detail.fallback, ...copy.detail.values }),
      verdict: check.verdict,
      scored: true,
      group: "fit",
    });
  }

  const type = reading?.typography;
  if (type) {
    rows.push({
      id: "type",
      label: t("workbench.component.fitLabelType", { defaultValue: "Type" }),
      detail: t("workbench.component.fitDetailType", {
        defaultValue: "Type: {{font}} {{size}}",
        font: shortFontFamily(type.fontFamily),
        size: type.fontSize,
      }),
      verdict: "unmeasured",
      scored: false,
      group: "info",
    });
  }
  const environment = environmentRow(reading?.environment, t, requested);
  if (environment) rows.push(environment);
  return rows;
}
