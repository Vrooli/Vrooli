import { useTranslation } from "@/i18n";
import type { DeviceRun } from "./api";
import { nameOf } from "./model";
import { Badge } from "./common";
import { Evidence } from "./Evidence";

interface NativeDetails { summary: DeviceRun["summary"] }

export function NativeSteps({ summary, running }: NativeDetails & { running: boolean }) {
  const { t } = useTranslation("workbench");
  function hint(kind?: string) {
    switch (kind) {
      case "frame-size": return t("frameMismatch");
      case "transport": return t("jobOffline");
      case "capability": return t("jobUnsupported");
      case "app-state": return t("checkDeviceState");
      case "text-mismatch": return t("deviceTextMismatch");
      case "target": return t("checkDeviceTarget");
      case "host-session": return t("checkSession");
      case "execution": return t("checkStep");
      default: return "";
    }
  }
  return <>
    {summary?.failure && <p className="wb-hint">{t(summary.failure === "dispatch" ? "dispatchFailure" : "incomplete")}</p>}
    {summary?.steps.map((step, i) => <div className="item row" key={i}>
      <small>{i + 1}</small><div className="grow wb-report-step"><strong>{step.kind ? nameOf(step.kind) : step.id}</strong><small>{hint(step.failure_class)}</small>
        {step.attempts && step.attempts > 1 ? <small>{t("attempts")} · {step.attempts}</small> : null}</div>
      <Badge status={step.status} />
    </div>)}
    {!summary?.steps.length && <p className="muted">{t(running ? "running" : "noStepsReported")}</p>}
  </>;
}

export function NativeEvidence({ summary }: NativeDetails) {
  const { t } = useTranslation("workbench");
  return <section className="panel stack">
    <h3>{t("evidence")}</h3>
    {summary?.evidence.length ? summary.evidence.map(ev => <div className="row wrap" key={ev.id}>
      <span className="grow">{ev.kind}<small>{ev.id}</small></span>
      {ev.redacted && ev.kind === "image" ? <Evidence src={"/api/v1/evidence/" + encodeURIComponent(ev.id)} title={ev.id} /> :
        !ev.redacted && <small>{t("privateEvidence")}</small>}
    </div>) : <p>{t("noEvidence")}</p>}
  </section>;
}
