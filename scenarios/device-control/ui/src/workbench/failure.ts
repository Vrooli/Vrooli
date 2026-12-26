import type { Issue } from "@/api/analysis";
import { i18n } from "@/i18n";
import { ActionType, WaitState } from "@vrooli/proto-types/browser-automation-studio/v1/actions/action_pb";
import type { TimelineEntry } from "@vrooli/proto-types/browser-automation-studio/v1/timeline/entry_pb";
import type { WorkflowNodeV2 } from "@vrooli/proto-types/browser-automation-studio/v1/workflows/definition_pb";
import { StepStatus } from "@vrooli/proto-types/browser-automation-studio/v1/base/shared_pb";
import { assertionChoices, waitStates } from "./model";

const numberFormats = new Map<string,Intl.NumberFormat>();
export function elapsedTime(ms: number, locale: string, long = false): string {
  const unit = ms < 1000 ? "millisecond" : ms < 60000 ? "second" : "minute";
  const key = [unit,locale,long].join("-");
  let formatter = numberFormats.get(key);
  if (!formatter) {
    formatter = new Intl.NumberFormat(locale, {
      style:"unit", unit, unitDisplay: long ? "long" : "short", maximumFractionDigits: unit === "millisecond" ? 0 : 1,
    });
    numberFormats.set(key,formatter);
  }
  return formatter.format(ms / (unit === "millisecond" ? 1 : unit === "second" ? 1000 : 60000));
}

// Run names generated from a recording already have a timestamp. Keep one
// timestamp, the actual run time, separate from the human-authored name.
export function reportTitle(name?: string, kind: "browser" | "device" = "browser") {
  if (!name) return i18n.t("workbench:runLabel");
  const parts = name.split(" · ");
  return parts[0] === i18n.t("workbench:recording") && parts.length === 2 &&
    /^[\d\p{Nd}\p{Cf}/.,،: -]+(?:AM|PM|ص|م)?$/iu.test(parts[1] ?? "")
    ? i18n.t(kind === "device" ? "workbench:recordedDeviceRun" : "workbench:recordingRun") : name;
}

export function stepTarget(node?: WorkflowNodeV2) {
  const p = node?.action?.params;
  switch (p?.case) {
    case "click": case "input": case "hover": case "assert": case "focus": case "blur":
      return p.value.selector;
    case "wait": return p.value.waitFor.case === "selector" ? p.value.waitFor.value : undefined;
    case "conditional": return p.value.selector;
    case "navigate":
      if (p.value.scenario) return p.value.scenario;
      try {
        const url = new URL(p.value.url);
        if (url.protocol === "http:" || url.protocol === "https:") return url.origin + url.pathname;
      } catch { return undefined; }
      return undefined;
    default: return undefined;
  }
}

// A continued error can precede the failure that actually stopped a run.
// Prefer the engine's attributed step when available, then its first failed row.
export function failedTimelineEntry(entries: TimelineEntry[], error?: string) {
  const index = Number(error?.match(/^step (\d+) failed:/i)?.[1]);
  const failed = entries.filter(entry => entry.aggregates?.status === StepStatus.FAILED);
  return failed.find(entry => entry.stepIndex === index) ?? failed[0];
}

function expectation(node?: WorkflowNodeV2) {
  const p = node?.action?.params;
  if (p?.case === "wait" && p.value.waitFor.case === "selector") {
    const state = p.value.state || WaitState.VISIBLE;
    const label = Object.entries(waitStates).find(([mode]) => mode === String(state))?.[1];
    return label && i18n.t(label, {ns:"workbench"});
  }
  if (p?.case !== "assert") return;
  const expected = p.value.expected?.kind;
  const label = Object.entries(assertionChoices).find(([mode]) => mode === String(p.value.mode))?.[1];
  return [p.value.negated ? i18n.t("workbench:negated") : "",label && i18n.t(label,{ns:"workbench"}),
    p.value.attributeName, expected?.case === "stringValue" ? expected.value : ""].filter(Boolean).join(" · ");
}

// Present the failed timeline row, not the zero-based step embedded in an
// engine diagnostic. Only known evidence can name a target or expected value.
export function failureSummary(error: string, locale: string, failed?: {entry: TimelineEntry; number: number}, node?: WorkflowNodeV2, offline=false) {
  const step = failed?.number;
  const expected = expectation(node);
  const raw = (failed?.entry.context?.error || error).slice(0,4096);
  const selector = raw.match(/waiting for locator\(['"]([#.]?[\w-]{1,100})['"]\)/i)?.[1];
  const target = stepTarget(node) || failed?.entry.aggregates?.focusedElement?.selector || selector;
  const type = failed?.entry.action?.type || node?.action?.type;
  const ms = Number(raw.match(/timeout\s+(\d{1,8})\s*ms\s+exceeded/i)?.[1]);
  const time = ms ? elapsedTime(ms,locale,true) : undefined;
  let title = step ? i18n.t("workbench:failedStep",{step}) : i18n.t("workbench:failedStart");
  let hint = i18n.t("workbench:checkDetails");
  let issue: Issue = "unknown";
  if (/simulation_unavailable|requested conditions no longer apply|could not (?:apply|confirm) the requested network/i.test(raw)) {
    issue="unavailable";
    hint=i18n.t("workbench:simulationUnavailable");
  } else if (!step) {
    if (/browser.+unavailable|capacity|no available (worker|browser)|session (closed|lost)|target closed/i.test(raw)) {
      issue = "unavailable";
      hint = i18n.t("workbench:checkBrowser");
    }
  } else if (type === ActionType.ASSERT) {
    issue = "expectation";
    title = i18n.t("workbench:failedCheck",{step});
    hint = i18n.t("workbench:checkExpectation");
  } else if (type === ActionType.NAVIGATE) {
    issue = "navigation";
    title = i18n.t("workbench:failedNavigation",{step});
    hint = i18n.t(offline ? "workbench:offlineNavigation" : "workbench:checkAddress");
  } else {
    const params = node?.action?.params;
    const wantGone = params?.case === "wait" && (params.value.state === WaitState.HIDDEN || params.value.state === WaitState.DETACHED);
    if (time) title = i18n.t("workbench:slowStep",{step,time});
    if (/strict mode violation|resolved to (?:[2-9]|[1-9]\d+) elements/i.test(raw)) {
      issue = "ambiguous";
      hint = i18n.t("workbench:checkAmbiguous");
    } else if (type === ActionType.WAIT) {
      issue = "wait";
      if (target) hint = i18n.t("workbench:checkWait");
    } else if (/intercepts pointer events|obscured by another element|another element would receive/i.test(raw)) {
      issue = "obstructed";
      hint = i18n.t("workbench:checkObstructed");
    } else if (/element (?:is )?(?:not enabled|disabled)|element is not editable/i.test(raw)) {
      issue = "disabled";
      hint = i18n.t("workbench:checkDisabled");
    } else if (/element (?:is )?(?:not visible|hidden)|resolved to hidden/i.test(raw)) {
      issue = "hidden";
      hint = i18n.t("workbench:checkHidden");
    } else if (time && !wantGone && selector && target === selector && !/resolved to|not visible|not enabled|intercepts pointer/i.test(raw)) {
      issue = "missing_element";
      title = i18n.t("workbench:missingElement",{step,time,target});
      hint = i18n.t("workbench:checkTarget");
    } else if (time || /timed out|timeout exceeded/i.test(raw)) {
      issue = "timeout";
      hint = i18n.t(target ? "workbench:checkTarget" : "workbench:checkTimeout");
    } else if (target) hint = i18n.t("workbench:validationHint");
  }
  if (offline && issue!=="unavailable" && issue!=="navigation") {
    hint = i18n.t("workbench:offlineStep") + " " + hint;
  }
  return {title, hint, target, expected, issue};
}
