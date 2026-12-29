import type { ConfirmLeavingResponse, GetLeavingResponse, LeavingItem, PlanLeavingResponse } from "@vrooli/proto-types/vrooli-onboarding/v1/setup/setup_pb";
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

/** The way out: review what goes and stays, then confirm the exact plan. A person runs the lines in their own terminal, never here. */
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

function ListView({ name, lists }: { name: string; lists: Items }) {
  return (
    <>
      {lists.filter((entry): entry is readonly [string, LeavingItem[]] => (entry[1]?.length ?? 0) > 0).map(([id, items]) => (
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

function Flow({ preview }: { preview: GetLeavingResponse }) {
  const api = useApi();
  const copy = useCopy();
  const [scope, setScope] = useState("all");
  const [keepData, setKeepData] = useState(true);
  const [plan, setPlan] = useState<PlanLeavingResponse>();
  const [confirmed, setConfirmed] = useState<ConfirmLeavingResponse>();
  const [confirmName, setConfirmName] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const blocked = Boolean(preview.desktopOnly) || Boolean(preview.blocked);
  const previewLists: Items = [
    ["goes", preview.goes], ["putBack", preview.putBack], ["stays", preview.stays], ["retained", preview.retained],
    ["cannotUndo", preview.cannotUndo], ["unsupported", preview.unsupported], ["recovery", preview.recovery], ["reinstall", preview.reinstall],
  ];

  async function makePlan() {
    setBusy(true);
    setError("");
    setConfirmed(undefined);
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
    try {
      setConfirmed(await api.setup.confirmLeaving(plan.planId, plan.reviewVersion, confirmName.trim(), plan.keepData));
    } catch (caught) {
      setError(refusal(caught).text);
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <Title>{t("leaving.title", { name: preview.computer?.name || t("leaving.thisComputer") })}</Title>
      {blocked ? <Note tone="bad" icon="mind">{preview.blocked || t("leaving.desktopOnly")}</Note> : null}
      <Facts facts={[
        preview.hostname && [t("leaving.computerName"), preview.hostname],
        preview.reclaimableBytes ? [t("leaving.reclaimable"), size(preview.reclaimableBytes)] : undefined,
        preview.retainedBytes ? [t("leaving.retainedSize"), size(preview.retainedBytes)] : undefined,
      ]} />
      <ListView name="leaving" lists={previewLists} />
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
            ["goes", plan.goes], ["putBack", plan.putBack], ["stays", plan.stays], ["cannotUndo", plan.cannotUndo],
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
                <Press disabled={busy} onClick={() => { setPlan(undefined); setConfirmed(undefined); setError(""); }}>{t("leaving.planAgain")}</Press>
              </div>
            </>
          ) : null}
          {confirmed ? (
            <>
              <Note icon="tick">{confirmed.recheck}</Note>
              <p className="sub">{t("leaving.how")}</p>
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
