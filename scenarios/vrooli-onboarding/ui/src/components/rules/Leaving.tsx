import {
  type ConfirmLeavingResponse,
  type ExecuteLeavingResponse,
  type GetLeavingResponse,
  LeavingExecutionOutcome,
  type LeavingItem,
  type LeavingResume,
  type PlanLeavingResponse,
  type VerifyLeavingResponse,
} from "@vrooli/proto-types/vrooli-onboarding/v1/setup/setup_pb";
import { useState } from "react";
import { useApi } from "../../api/context";
import { useCopy } from "../../hooks/useCopy";
import { refusal } from "../../hooks/useChange";
import { useScene } from "../../hooks/usePicture";
import { useLeaving } from "../../hooks/useSetup";
import { t } from "../../i18n";
import { sentence, size } from "../../lib/words";
import { Go, Press } from "../pieces/controls";
import { Dozen, Fold } from "../pieces/lists";
import { Back, Facts, Loaded, Note, Title, Words } from "../pieces/words";

/** The way out: review what goes and stays, confirm the exact plan, then separately approve real removal and observe what remains. Terminal lines are only a fallback. */
export function Leaving() {
  useScene({ closed: true, dark: true });
  return (
    <>
      <Back to="/rules">{t("title.rules")}</Back>
      <Loaded query={useLeaving()}>{(data) => <Flow preview={data} />}</Loaded>
    </>
  );
}

type Items = readonly (readonly [string, LeavingItem[] | undefined])[];

const sameItems = (left: LeavingItem[] | undefined, right: LeavingItem[] | undefined): boolean => {
  if (!left?.length || !right || left.length !== right.length) return false;
  return left.every((item, index) => {
    const other = right[index];
    return other !== undefined && item.label === other.label && item.detail === other.detail && item.bytes === other.bytes;
  });
};

function ListView({ name, lists }: { name: string; lists: Items }) {
  const shown: [string, LeavingItem[]][] = [];
  for (const [id, items] of lists) {
    if (!items?.length || shown.some(([, other]) => sameItems(other, items))) continue;
    shown.push([id, items]);
  }
  return (
    <>
      {shown.map(([id, items]) => (
        <Fold key={id} name={`${name} ${id}`} title={t(`leaving.${id}`)} note={items.map((item) => item.label).slice(0, 1).join("")}>
          {() => <Dozen name={`${name} ${id}`} items={items} render={(item) => <Item key={`${item.label}-${item.detail}`} item={item} />} />}
        </Fold>
      ))}
    </>
  );
}

const Item = ({ item: { label, detail, bytes } }: { item: LeavingItem }) => (
  <li className="arow">
    <Words name={label} note={sentence(detail) + (bytes !== undefined ? ` (${size(bytes)})` : "")} />
  </li>
);

function resumePlan(preview: GetLeavingResponse, resume: LeavingResume): PlanLeavingResponse {
  return {
    computer: preview.computer, planId: resume.planId, planHash: resume.planHash, reviewVersion: resume.reviewVersion,
    hostname: resume.hostname, scope: resume.scope, keepData: resume.keepData,
    goes: resume.goes, stays: resume.retained,
    recovery: resume.recovery, reinstall: resume.reinstall,
    reclaimableBytes: resume.reclaimableBytes, retainedBytes: resume.retainedBytes,
  } as PlanLeavingResponse;
}

function Flow({ preview }: { preview: GetLeavingResponse }) {
  const api = useApi();
  const copy = useCopy();
  const [scope, setScope] = useState("all");
  const [keepData, setKeepData] = useState(true);
  const [plan, setPlan] = useState<PlanLeavingResponse>();
  const [confirmed, setConfirmed] = useState<ConfirmLeavingResponse>();
  const [confirmName, setConfirmName] = useState("");
  const [approved, setApproved] = useState(false);
  const [result, setResult] = useState<ExecuteLeavingResponse>();
  const [checked, setChecked] = useState<VerifyLeavingResponse>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [terminal, setTerminal] = useState(false);
  const [resultTerminal, setResultTerminal] = useState(false);

  const blocked = preview.desktopOnly || preview.blocked;
  const resume = preview.resume;
  const previewLists: Items = [
    ["goes", preview.goes], ["putBack", preview.putBack], ["retained", preview.retained], ["stays", preview.stays],
    ["cannotUndo", preview.cannotUndo], ["unsupported", preview.unsupported], ["recovery", preview.recovery], ["reinstall", preview.reinstall],
  ];

  async function makePlan() {
    setBusy(true);
    setError("");
    setConfirmed(undefined);
    setResult(undefined);
    setChecked(undefined);
    setApproved(false);
    setTerminal(false);
    setResultTerminal(false);
    try {
      setPlan(await api.setup.planLeaving(scope, keepData));
    } catch (caught) {
      setError(refusal(caught).text);
    } finally {
      setBusy(false);
    }
  }

  async function confirmPlan() {
    if (!plan) return;
    setBusy(true);
    setError("");
    setResult(undefined);
    setChecked(undefined);
    setApproved(false);
    setResultTerminal(false);
    try {
      setConfirmed(await api.setup.confirmLeaving(plan.planId, plan.reviewVersion, confirmName.trim(), plan.keepData));
    } catch (caught) {
      setError(refusal(caught).text);
    } finally {
      setBusy(false);
    }
  }

  async function executePlan() {
    if (!plan || !confirmed || !approved) return;
    setBusy(true);
    setError("");
    setChecked(undefined);
    try {
      const answer = await api.setup.executeLeaving(plan.planId, plan.reviewVersion, confirmName.trim(), plan.keepData, plan.scope, true);
      setResult(answer);
      setApproved(false);
      setResultTerminal(false);
    } catch (caught) {
      setError(refusal(caught).text);
    } finally {
      setBusy(false);
    }
  }

  async function checkAgain() {
    if (!plan) return;
    setBusy(true);
    setError("");
    try {
      setChecked(await api.setup.verifyLeaving(plan.planId, plan.reviewVersion, plan.keepData, plan.scope));
    } catch (caught) {
      setError(refusal(caught).text);
    } finally {
      setBusy(false);
    }
  }

  const outcome = result?.outcome;
  const fallback = Boolean(result && (result.applyCommand || result.verifyCommand));
  const retryable = Boolean(result && result.retryable && !result.blocked && !result.desktopOnly);
  const resultMessage = result ? (result.desktopOnly ? t("leaving.desktopOnly") : result.message || result.blocked) : "";

  return (
    <>
      <Title>{t("leaving.title", { name: preview.computer?.name || t("leaving.thisComputer") })}</Title>
      {blocked ? <Note tone="bad" icon="mind">{preview.desktopOnly ? t("leaving.desktopOnly") : preview.blocked}</Note> : null}
      <Facts facts={[
        preview.hostname && [t("leaving.computerName"), preview.hostname],
        preview.reclaimableBytes ? [t("leaving.reclaimable"), size(preview.reclaimableBytes)] : undefined,
        preview.retainedBytes ? [t("leaving.retainedSize"), size(preview.retainedBytes)] : undefined,
      ]} />
      <ListView name="leaving" lists={previewLists} />
      {resume && !blocked && !plan ? (
        <Fold name="leaving resume" title={t("leaving.resumeTitle")} note={resume.note}>
          {() => (
            <>
              <Note icon="mind">{resume.note}</Note>
              <ListView name="leaving resume" lists={[
                ["removed", resume.removed], ["remaining", resume.remaining],
                ["notChecked", resume.notChecked], ["retained", resume.retained],
                ["recovery", resume.recovery], ["reinstall", resume.reinstall],
              ]} />
              <div className="acts">
                <Press look="main" disabled={busy} onClick={() => { setPlan(resumePlan(preview, resume)); setKeepData(resume.keepData); setConfirmName(""); setError(""); setResultTerminal(false); }}>
                  {t("leaving.resumePlan")}
                </Press>
              </div>
            </>
          )}
        </Fold>
      ) : null}
      {!blocked && !plan ? (
        <>
          <fieldset className="rows">
            <legend>{t("leaving.scope")}</legend>
            {(["all", "runtime", "agent"] as const).map((id) => (
              <label key={id}>
                <input type="radio" name="leaving-scope" value={id} checked={scope === id} onChange={() => { setScope(id); }} />
                {t(`leaving.scope.${id}`)}
              </label>
            ))}
          </fieldset>
          <label>
            <input type="checkbox" checked={keepData} onChange={(event) => { setKeepData(event.target.checked); }} />
            {t("leaving.keepData")}
          </label>
          <p className="fine">{t("leaving.keepDataWhy")}</p>
          <div className="acts">
            <Press look="main" disabled={busy} onClick={() => { void makePlan(); }}>{t(busy ? "leaving.planning" : "leaving.plan")}</Press>
          </div>
        </>
      ) : null}
      {plan && !blocked ? (
        <>
          <Title sub={t("leaving.reviewSub", { hostname: plan.hostname, scope: plan.scope })}>{t("leaving.review")}</Title>
          <Facts facts={[
            plan.reclaimableBytes ? [t("leaving.reclaimable"), size(plan.reclaimableBytes)] : undefined,
            plan.retainedBytes ? [t("leaving.retainedSize"), size(plan.retainedBytes)] : undefined,
          ]} />
          <ListView name="leaving plan" lists={[
            ["goes", plan.goes], ["putBack", plan.putBack], ["retained", plan.stays], ["cannotUndo", plan.cannotUndo],
            ["unsupported", plan.unsupported], ["recovery", plan.recovery], ["reinstall", plan.reinstall],
          ]} />
          {plan.blocked ? <Note tone="bad" icon="mind">{plan.blocked}</Note> : !confirmed ? (
            <>
              <p className="sub">{t("leaving.confirmHow", { hostname: plan.hostname })}</p>
              <label>
                {t("leaving.confirmName")}
                <input type="text" autoComplete="off" value={confirmName} onChange={(event) => { setConfirmName(event.target.value); }} />
              </label>
              <div className="acts">
                <Press look="main" disabled={busy || confirmName.trim() !== plan.hostname} onClick={() => { void confirmPlan(); }}>{t(busy ? "leaving.confirming" : "leaving.confirm")}</Press>
                <Press disabled={busy} onClick={() => { setPlan(undefined); setConfirmed(undefined); setResult(undefined); setChecked(undefined); setError(""); setResultTerminal(false); }}>{t("leaving.planAgain")}</Press>
              </div>
            </>
          ) : null}
          {confirmed && !result ? (
            <>
              <Note icon="tick">{confirmed.recheck}</Note>
              <p className="sub">{t("leaving.executeHow", { hostname: plan.hostname })}</p>
              <label>
                <input type="checkbox" checked={approved} onChange={(event) => { setApproved(event.target.checked); }} />
                {t("leaving.approveIrreversible")}
              </label>
              <div className="acts">
                <Press look="main" disabled={busy || !approved} onClick={() => { void executePlan(); }}>{t(busy ? "leaving.removing" : "leaving.execute")}</Press>
                {confirmed.applyCommand || confirmed.verifyCommand ? <Press disabled={busy} onClick={() => { setTerminal(!terminal); }}>{t("leaving.terminalFallback")}</Press> : null}
              </div>
              {terminal ? (
                <>
                  <p className="fine">{t("leaving.terminalFallbackWhy")}</p>
                  <CommandLine label={t("leaving.applyLine")} command={confirmed.applyCommand} />
                  <CommandLine label={t("leaving.verifyLine")} command={confirmed.verifyCommand} />
                  <div className="acts">
                    <Press onClick={() => { void copy(confirmed.applyCommand); }}>{t("leaving.copyApply")}</Press>
                    <Press onClick={() => { void copy(confirmed.verifyCommand); }}>{t("leaving.copyVerify")}</Press>
                  </div>
                </>
              ) : null}
            </>
          ) : null}
          {result ? (
            <>
              <Note tone={outcome === LeavingExecutionOutcome.REMOVED ? undefined : "bad"} icon={outcome === LeavingExecutionOutcome.REMOVED ? "tick" : "mind"}>{resultMessage}</Note>
              {result.blocked && !result.desktopOnly && result.message ? <Note tone="bad" icon="mind">{result.blocked}</Note> : null}
              <ListView name="leaving result" lists={[
                ["removed", result.removed], ["remaining", result.remaining], ["notChecked", result.notChecked],
                ["retained", result.retained], ["stays", result.stays], ["unsupported", result.unsupported],
                ["recovery", result.recovery], ["reinstall", result.reinstall],
              ]} />
              <div className="acts">
                {!result.blocked ? <Press disabled={busy} onClick={() => { void checkAgain(); }}>{t("leaving.checkAgain")}</Press> : null}
                {retryable ? (
                  <>
                    <label>
                      <input type="checkbox" checked={approved} onChange={(event) => { setApproved(event.target.checked); }} />
                      {t("leaving.approveRetry")}
                    </label>
                    <Press look="main" disabled={busy || !approved} onClick={() => { void executePlan(); }}>{t("leaving.retry")}</Press>
                  </>
                ) : null}
                <Press disabled={busy} onClick={() => { setPlan(undefined); setConfirmed(undefined); setResult(undefined); setChecked(undefined); setError(""); setResultTerminal(false); }}>{t("leaving.planAgain")}</Press>
              </div>
              {fallback ? (
                <>
                  <div className="acts">
                    <Press disabled={busy} onClick={() => { setResultTerminal(!resultTerminal); }}>{t("leaving.terminalFallback")}</Press>
                  </div>
                  {resultTerminal ? (
                    <>
                      <p className="fine">{t("leaving.terminalFallbackWhy")}</p>
                      <CommandLine label={t("leaving.applyLine")} command={result.applyCommand} />
                      <CommandLine label={t("leaving.verifyLine")} command={result.verifyCommand} />
                      <div className="acts">
                        <Press onClick={() => { void copy(result.applyCommand); }}>{t("leaving.copyApply")}</Press>
                        <Press onClick={() => { void copy(result.verifyCommand); }}>{t("leaving.copyVerify")}</Press>
                      </div>
                    </>
                  ) : null}
                </>
              ) : null}
              {checked ? (
                <>
                  <Note icon={checked.complete ? "tick" : "mind"}>{checked.message}</Note>
                  <ListView name="leaving check" lists={[
                    ["removed", checked.removed], ["remaining", checked.remaining], ["notChecked", checked.notChecked],
                    ["retained", checked.retained], ["unsupported", checked.unsupported],
                    ["recovery", checked.recovery], ["reinstall", checked.reinstall],
                  ]} />
                </>
              ) : null}
            </>
          ) : null}
        </>
      ) : null}
      {error ? <Note tone="bad" icon="mind">{error}</Note> : null}
      <div className="acts">
        <Go to="/rules" className="mainlink">{t("leaving.stay")}</Go>
      </div>
    </>
  );
}

function CommandLine({ label, command }: { label: string; command: string }) {
  if (!command) return null;
  return (
    <>
      <p className="fine">{label}</p>
      <pre className="line" tabIndex={0}>{command}</pre>
    </>
  );
}
