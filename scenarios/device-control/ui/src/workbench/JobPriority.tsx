import { useId } from "react";
import { useTranslation } from "@/i18n";
import { reasons, type JobRun, type PriorityPreview } from "./jobs";

export function PriorityOptions({preview, cases, recommend, change, busy}: {
  preview:PriorityPreview; cases:string[]; recommend:boolean; change:(selected:boolean)=>void; busy:boolean;
}) {
  const { t } = useTranslation("workbench");
  const choiceID = useId();
  return <>
    <div className="wb-monitor stack tight">
      <strong>{t("localTarget")} · <bdi>{preview.target}</bdi></strong>
      {cases.map((path,index) => <div key={path}><code dir="ltr">{preview.routes[index]}</code><small dir="ltr">{path}</small></div>)}
    </div>
    <fieldset className="wb-priority stack" disabled={busy}>
      <legend>{t("chooseReview")}</legend>
      <div className="wb-priority-options">
      <label className="row" htmlFor={choiceID + "-local"}>
        <input id={choiceID + "-local"} type="radio" name="priority" checked={!recommend} onChange={() => change(false)}/>
        <span className="grow">{t("localOnly")}<small>{t("allLocalHelp")}</small></span>
      </label>
      <label className="row" htmlFor={choiceID + "-metered"}>
        <input id={choiceID + "-metered"} type="radio" name="priority" checked={recommend} disabled={!preview.digest || !!preview.reason} onChange={() => change(true)}/>
        <span className="grow">{t("onePriority")}<small>{t("outboundPriority")}</small></span>
      </label>
      </div>
      {preview.reason && <p className="wb-hint" role="status">{t(reasons[preview.reason])}</p>}
      {recommend && <small>{t("metering")}</small>}
    </fieldset>
  </>;
}

const explanation = {entry:"priorityEntry",task:"priorityTask",status:"priorityStatus",insufficient:"plannerAbstained"} as const;
export function PriorityOutcome({run}:{run:JobRun}) {
  const { t, i18n } = useTranslation("workbench");
  const receipt = run.result.planner;
  if (!receipt) return run.result.cases?.length ? <strong>{t("localOnly")}</strong> : null;
  const amount = receipt.charge_micros;
  const charge = amount === undefined ? t(run.status === "running" ? "chargePending" : "chargeUnknown") :
    new Intl.NumberFormat(i18n.language,{style:"currency",currency:"USD",maximumFractionDigits:6}).format(amount/1_000_000);
  return <div className="wb-monitor stack tight">
    <strong>{t("agentRecommendation")}</strong>
    {receipt.reason && receipt.reason !== "insufficient" && <span>{t(explanation[receipt.reason])}</span>}
    <small>{t("reportedCharge")} · <bdi>{charge}</bdi></small>
  </div>;
}
