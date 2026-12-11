import { asVerdict, type Verdict } from "../verdicts";
import type { Translate } from "../translate";
import type { ContextCheckRow } from "./contextChecks";
import { copyFor } from "./fixtureCheckCopy";
import type { PreviewEnvironment } from "./previewEnvironment";
import { finite, record, text } from "./fixtureValue";
import {
  environmentRow,
  parseFixtureEnvironment,
  type FixtureEnvironmentReading,
} from "./fixtureEnvironment";

/**
 * What the preview harness measured about one rendered fixture.
 *
 * `harness.js` owns every rule and threshold (touch size, contrast, clipping,
 * containment) and emits the result as `rcl-fixture-checks/v2`. The same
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

/**
 * The harness owns the list of checks, so an id is just a string; the ones
 * named here have bespoke copy and a place in the display order, and any other
 * id is shown generically after them rather than dropped.
 */
export type FixtureCheckId = string;

/**
 * Display order of the checks every harness reports. `render` only surfaces
 * when the fixture drew nothing. A check from this list that a payload left
 * out is shown unmeasured rather than skipped.
 */
const CORE_CHECKS: readonly FixtureCheckId[] = [
  "render",
  "size",
  "touch",
  "contrast",
  "clip",
  "contain",
];

/** Newer than the core set: shown when reported, never invented for an older payload. */
const OPTIONAL_CHECKS: readonly FixtureCheckId[] = ["words", "context"];

export interface FixtureCheck {
  id: FixtureCheckId;
  verdict: Verdict;
  /** The harness's name for why a check did not run or apply (`no-text`, `no-stage`…). */
  reason: string;
  value: Record<string, unknown>;
}

export interface FixtureTypography {
  fontFamily: string;
  fontSize: string;
  label: string;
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
      fontFamily && fontSize ? { fontFamily, fontSize, label: text(type?.label) ?? "" } : null,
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

  const known = [...CORE_CHECKS, ...OPTIONAL_CHECKS];
  const unknown = (reading?.checks ?? [])
    .map((check) => check.id)
    .filter((id) => !known.includes(id));
  for (const id of [...CORE_CHECKS, ...OPTIONAL_CHECKS, ...unknown]) {
    if (!byId.has(id) && !CORE_CHECKS.includes(id)) continue;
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
