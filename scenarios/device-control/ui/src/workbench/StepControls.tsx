import { create } from "@bufbuild/protobuf";
import { useState } from "react";
import { WaitState, type AssertParams, type WaitParams } from "@vrooli/proto-types/browser-automation-studio/v1/actions/action_pb";
import { AssertionMode } from "@vrooli/proto-types/browser-automation-studio/v1/base/shared_pb";
import {
  NodeExecutionSettingsSchema, ResilienceConfigSchema, type WorkflowNodeV2,
} from "@vrooli/proto-types/browser-automation-studio/v1/workflows/definition_pb";
import { JsonValueSchema } from "@vrooli/proto-types/common/v1/types_pb";
import { useTranslation } from "@/i18n";
import { assertionChoices, attributeCheck, expectedCheck, waitStates } from "./model";

export function Numeric({ label, value, change, min = 0, max = 120000, step = 1 }: {
  label: string; value?: number; change: (n: number) => void; min?: number; max?: number; step?: number;
}) {
  const { t } = useTranslation("workbench");
  // Keep partial input local. Deleting a coordinate must not silently turn it
  // into zero, and invalid values must never enter the native definition.
  const [partial, setPartial] = useState<string>();
  return <label className="field">{label}<input type="number" dir="ltr" min={min} max={max} step={step}
    value={partial ?? value ?? ""} aria-invalid={partial !== undefined}
    onChange={e => {
      const field = e.currentTarget;
      if (field.value === "" || !field.validity.valid) { setPartial(field.value); return; }
      setPartial(undefined); change(field.valueAsNumber);
    }} onBlur={() => setPartial(undefined)} />
    {partial !== undefined && <small>{t("enterNumber", {min, max})}</small>}
  </label>;
}

type Change = (apply: (n: WorkflowNodeV2) => void) => void;

export function CheckFields({ check, change }: { check: AssertParams; change: Change }) {
  const { t } = useTranslation("workbench");
  const expected = check.expected?.kind;
  function update(apply: (p: AssertParams) => void) {
    change(n => {
      const p = n.action?.params;
      if (p?.case === "assert") apply(p.value);
    });
  }
  return <>
    <label className="field">{t("check")}
      <select value={check.mode} onChange={e => update(p => {
        p.mode = Number(e.target.value);
        if (!expectedCheck(p.mode)) p.expected = undefined;
        if (!attributeCheck(p.mode)) p.attributeName = undefined;
      })}>
        {check.mode === AssertionMode.UNSPECIFIED && <option value={check.mode}>{t("needsReview")}</option>}
        {Object.entries(assertionChoices).map(([mode,label]) => <option key={mode} value={mode}>{t(label)}</option>)}
      </select>
    </label>
    {attributeCheck(check.mode) && <label className="field">{t("attributeName")}
      <input value={check.attributeName ?? ""} onChange={e => update(p => { p.attributeName = e.target.value; })} />
    </label>}
    {expectedCheck(check.mode) && <>
      {expected?.case && expected.case !== "stringValue" ? <small>{t("typedExpected")}</small> :
        <label className="field">{t("expectedValue")}
          <input autoComplete="off" value={expected?.value ?? ""} onChange={e => update(p => {
            p.expected = create(JsonValueSchema, {kind:{case:"stringValue",value:e.target.value}});
          })} />
        </label>}
      <label className="row"><input type="checkbox" checked={check.caseSensitive ?? true}
        onChange={e => update(p => { p.caseSensitive = e.target.checked; })} />{t("caseSensitive")}</label>
    </>}
    <label className="row"><input type="checkbox" checked={check.negated ?? false}
      onChange={e => update(p => { p.negated = e.target.checked; })} />{t("negated")}</label>
    <label className="field">{t("failureMessage")}<input autoComplete="off" value={check.failureMessage ?? ""}
      onChange={e => update(p => { p.failureMessage = e.target.value || undefined; })} /></label>
  </>;
}

export function WaitFields({ wait, change }: { wait: WaitParams; change: Change }) {
  const { t } = useTranslation("workbench");
  function update(apply: (params: WaitParams) => void) {
    change(n => {
      const p = n.action?.params;
      if (p?.case === "wait") apply(p.value);
    });
  }
  return <>
    <label className="field">{t("waitMode")}
      <select value={wait.waitFor.case ?? ""} onChange={e => update(p => {
        p.waitFor = e.target.value === "durationMs" ? {case:"durationMs",value:500} : {case:"selector",value:""};
        p.state = undefined;
      })}>
        {!wait.waitFor.case && <option value="">{t("needsReview")}</option>}
        <option value="durationMs">{t("duration")}</option><option value="selector">{t("selector")}</option>
      </select>
    </label>
    {wait.waitFor.case === "durationMs" ? <Numeric label={t("duration")} max={300000} value={wait.waitFor.value}
      change={ms => update(p => { p.waitFor = {case:"durationMs",value:ms}; })} />
      : wait.waitFor.case === "selector" && <>
        <label className="field">{t("selector")}<input value={wait.waitFor.value} onChange={e => update(p => {
          p.waitFor = {case:"selector",value:e.target.value};
        })} /></label>
        <label className="field">{t("waitState")}<select value={wait.state || WaitState.VISIBLE}
          onChange={e => update(p => { p.state = Number(e.target.value); })}>
          {Object.entries(waitStates).map(([state,label]) => <option key={state} value={state}>{t(label)}</option>)}
        </select></label>
      </>}
  </>;
}

function timedAction(node: WorkflowNodeV2) {
  const p = node.action?.params;
  switch (p?.case) {
    case "wait": return p.value.waitFor.case === "selector" ? p.value : undefined;
    case "navigate": case "conditional": case "extract": case "assert": case "hover": case "focus": case "blur":
      return p.value;
    default: return undefined;
  }
}

export function Recovery({ node, change }: { node: WorkflowNodeV2; change: Change }) {
  const { t } = useTranslation("workbench");
  const timed = timedAction(node), settings = node.executionSettings;
  const attempts = settings?.resilience?.maxAttempts ?? 1;
  const kind = node.action?.params.case;
  const safeRetry = kind === "wait" || kind === "assert" || kind === "screenshot" || kind === "extract";
  function resilience(patch: { maxAttempts?: number; delayMs?: number }) {
    change(n => {
      n.executionSettings ??= create(NodeExecutionSettingsSchema);
      n.executionSettings.resilience = create(ResilienceConfigSchema, { ...n.executionSettings.resilience, ...patch });
    });
  }
  return <details className="wb-details"><summary>{t("timing")}</summary><div className="wb-fields">
    <Numeric label={t("timeout")} max={300000} value={timed?.timeoutMs ?? settings?.timeoutMs} change={value => change(n => {
      const action = timedAction(n);
      if (action) action.timeoutMs = value;
      else {
        n.executionSettings ??= create(NodeExecutionSettingsSchema);
        n.executionSettings.timeoutMs = value;
      }
    })} />
    <label className="field">{t("failureBehavior")}
      <select value={settings?.continueOnError ? "continue" : "stop"} onChange={e => change(n => {
        n.executionSettings ??= create(NodeExecutionSettingsSchema);
        n.executionSettings.continueOnError = e.target.value === "continue";
      })}>
        <option value="stop">{t("stopProgram")}</option><option value="continue">{t("continueProgram")}</option>
      </select>
    </label>
    {(safeRetry || attempts > 1) && <Numeric label={t("retryCount")} value={attempts-1} max={safeRetry ? 3 : 0}
      change={value => resilience({maxAttempts:value+1})} />}
    {attempts > 1 && (safeRetry ? <Numeric label={t("retryDelay")} value={settings?.resilience?.delayMs}
      change={value => resilience({delayMs:value})} /> : <small>{t("retrySafety")}</small>)}
  </div></details>;
}
