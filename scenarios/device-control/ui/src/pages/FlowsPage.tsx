/* eslint-disable @typescript-eslint/use-unknown-in-catch-callback-variable, @typescript-eslint/no-misused-promises */
import { useEffect, useState } from "react";
import { Card, CardContent, CardHeader, CardTitle } from "@vrooli/react-component-library/Card/1";
import { Button } from "@vrooli/react-component-library/Button/2";
import { acquireSession, killSession, listDevices, listStrategies, releaseSession, runFlow, validateFlow, type Device, type FlowEvidence, type FlowResult, type Session, type Strategy } from "../api/deviceControl";
import { API_BASE } from "../api/client";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { selectors } from "../consts/selectors";
import { buildApiUrl } from "@vrooli/api-base";
import { Textarea as RclTextarea } from "@vrooli/react-component-library/Textarea/1";
import { Select as RclSelect } from "@vrooli/react-component-library/Select/2";

const starter = JSON.stringify({ id: "smoke-flow", name: "Smoke flow", steps: [{ id: "observe", kind: "observe", required_capabilities: ["screenshot"], timeout_ms: 1000 }] }, null, 2);

function hasAvailableCapability(device: Device, capability: string) {
  return device.status === "available" && device.capabilities.some((item) => item.name === capability && item.status === "available");
}

export function FlowsPage() {
  const { t } = useTranslation();
  const [strategies, setStrategies] = useState<Strategy[]>([]);
  const [devices, setDevices] = useState<Device[]>([]);
  const [devicesLoading, setDevicesLoading] = useState(true);
  const [device, setDevice] = useState("");
  const [run, setRun] = useState<Omit<FlowResult, "chapters" | "evidence"> & { chapters: NonNullable<FlowResult["chapters"]>; evidence: FlowEvidence[] }>();
  const [strategy, setStrategy] = useState("");
  const [flow, setFlow] = useState(starter);
  const [report, setReport] = useState<{ runnable?: boolean; gaps?: string[]; warnings?: string[] }>();
  const [activeSession, setActiveSession] = useState<Session>();
  const [running, setRunning] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    Promise.all([listStrategies(), listDevices()]).then(([strategyResult, deviceResult]) => { setStrategies(strategyResult.strategies); setStrategy(strategyResult.strategies[0]?.id ?? ""); setDevices(deviceResult.devices); const selected = deviceResult.devices.find((item) => hasAvailableCapability(item, "screenshot")) ?? deviceResult.devices.find((item) => item.status === "available"); setDevice(selected?.id ?? ""); }).catch((e: Error) => setError(e.message)).finally(() => setDevicesLoading(false));
  }, []);

  async function validate() {
    try { setError(""); setReport(await validateFlow(strategy, JSON.parse(flow))); }
    catch (e) { setError(e instanceof Error ? e.message : t(strings.pages.flows.invalidFlow)); }
  }
  async function execute() {
    try {
      setError("");
      setRunning(true);
      const definition: unknown = JSON.parse(flow) as unknown;
      const lease = await acquireSession(device, "browser-operator");
      setActiveSession(lease.session);
      try {
        const result = await runFlow(device, "browser-operator", lease.session.lease_token ?? "", definition);
        setRun({
          ...result,
          chapters: Array.isArray(result.chapters) ? result.chapters : [],
          evidence: Array.isArray(result.evidence) ? result.evidence : [],
        });
      } finally {
        setActiveSession(undefined);
        await releaseSession(lease.session.id).catch(() => undefined);
      }
    }
    catch (e) { setError(e instanceof Error ? e.message : t(strings.pages.flows.flowFailed)); }
    finally { setRunning(false); }
  }
  async function killActiveSession() { if (!activeSession) return; try { await killSession(activeSession.id); setActiveSession(undefined); } catch (e) { setError(e instanceof Error ? e.message : t(strings.pages.flows.sessionKillFailed)); } }

  return (
    <section data-testid={selectors.pages.flows} className="flex flex-col gap-4" aria-labelledby="flows-heading">
      <h2 id="flows-heading" className="text-2xl font-semibold">{t(strings.pages.flows.title)}</h2>
      <p className="text-app-muted-foreground">{t(strings.pages.flows.description)}</p>
      <div className="grid gap-4 lg:grid-cols-2">
        <Card><CardHeader><CardTitle>{t(strings.pages.flows.flowDefinition)}</CardTitle></CardHeader><CardContent className="flex flex-col gap-3">
          <label htmlFor="flow-strategy">{t(strings.pages.flows.strategy)}</label>
          <RclSelect options={[...strategies.map((item) => ({ value: String(item.id), label: String(t(strings.pages.flows.strategyOption, { id: item.id, status: item.status })) }))]} id="flow-strategy" data-testid={selectors.pages.flowStrategy} value={strategy} onValueChange={(selectedValue) => setStrategy(selectedValue)} className="rounded-md border bg-transparent p-2"></RclSelect>
          <label htmlFor="flow-device">{t(strings.pages.flows.device)}</label>
          <RclSelect options={[...devices.filter((item) => item.status === "available").map((item) => ({ value: String(item.id), label: String(t(strings.pages.flows.deviceOption, { name: item.model || item.name, id: item.serial || item.id })) }))]} id="flow-device" data-testid={selectors.pages.flowDevice} value={device} onValueChange={(selectedValue) => setDevice(selectedValue)} className="rounded-md border bg-transparent p-2"></RclSelect>
          <label htmlFor="flow-json">{t(strings.pages.flows.json)}</label>
          <RclTextarea id="flow-json" data-testid={selectors.pages.flowDefinition} value={flow} onChange={(e) => setFlow(e.target.value)} rows={14} className="rounded-md border bg-transparent p-3 font-mono text-base" />
          <div className="flex gap-2"><Button data-testid={selectors.pages.flowValidate} onClick={validate}>{t(strings.pages.flows.validate)}</Button>{!devicesLoading && <Button data-testid={selectors.pages.flowRun} onClick={() => void execute()} disabled={running || !device}>{running ? t(strings.pages.flows.running) : t(strings.pages.flows.acquireAndRun)}</Button>}</div>
          {activeSession && <div data-testid={selectors.pages.flowActiveSession} className="rounded-md border border-app-destructive/40 p-3" role="status"><p className="font-medium">{t(strings.pages.flows.liveSession, { id: activeSession.id })}</p><p className="text-sm text-app-muted-foreground">{t(strings.pages.flows.killAvailable)}</p><Button data-testid={selectors.pages.flowKillSession} className="mt-2" onClick={() => void killActiveSession()} aria-label={t(strings.pages.flows.killActiveSession)}>{t(strings.pages.flows.killActiveSession)}</Button></div>}
          {error && <p data-testid={selectors.pages.flowError} role="alert" className="text-red-600">{error}</p>}
        </CardContent></Card>
        <Card data-testid={selectors.pages.flowGapReport}><CardHeader><CardTitle>{t(strings.pages.flows.capabilityGapReport)}</CardTitle></CardHeader><CardContent>
          {report ? <div role="status"><p className={report.runnable ? "text-emerald-600" : "text-amber-600"}>{report.runnable ? t(strings.pages.flows.runnable) : t(strings.pages.flows.blockedBeforeExecution)}</p>{(report.gaps ?? []).map((gap) => <p key={gap} className="mt-2 text-sm">{gap}</p>)}{(report.warnings ?? []).map((warning) => <p key={warning} className="mt-2 text-sm text-app-muted-foreground">{warning}</p>)}</div> : <p className="text-app-muted-foreground">{t(strings.pages.flows.noValidation)}</p>}
        </CardContent></Card>
        <Card data-testid={run ? selectors.pages.flowRunReview : undefined}>
          <CardHeader><CardTitle>{t(strings.pages.flows.runReview)}</CardTitle></CardHeader>
          <CardContent>
            {run ? (
              <div className="flex flex-col gap-2">
                <p role="status">{run.disposition}</p>
                {run.chapters.map((chapter) => (
                  <p key={chapter.id} className="text-sm">
                    {t(strings.pages.flows.chapterSummary, { id: chapter.id, disposition: chapter.disposition, message: chapter.message })}
                  </p>
                ))}
                {(run.resolutions ?? []).map((resolution) => (
                  <p key={`${resolution.target}-${resolution.rung}`} className="text-sm">
                    {t(strings.pages.flows.resolutionSummary, { target: resolution.target, rung: resolution.rung, confidence: resolution.confidence.toFixed(2) })}
                  </p>
                ))}
                <p className="font-medium">{t(strings.pages.flows.retainedEvidence, { count: run.evidence.length })}</p>
                {run.evidence.map((ref) => (
                  <div key={ref.id} className={`rounded-md border p-2 ${ref.disposition === "degraded" ? "border-amber-500" : ""}`}>
                    <p className="text-sm">
                      <span>{ref.id}</span> <span aria-hidden="true">·</span> <span>{ref.kind}</span> <span aria-hidden="true">·</span>
                      <span>{ref.checksum ?? t(strings.pages.flows.checksumUnavailable)}</span> <span aria-hidden="true">·</span>
                      <span>{ref.size_bytes}</span> {t(strings.pages.flows.bytes)} <span aria-hidden="true">·</span>
                      <span>{t(strings.pages.flows.redactionVerified, { verified: String(ref.redaction_verified) })}</span>
                      <span aria-hidden="true">·</span> {(ref.applied_rules ?? []).join(", ")}
                    </p>
                    {ref.disposition === "degraded" && (
                      <p role="status" className="font-medium text-amber-700">
                        {t(strings.pages.flows.degradedEvidence, { reason: ref.disposition_reason ?? t(strings.pages.flows.dispositionReasonUnavailable) })}
                      </p>
                    )}
                    {ref.kind === "image" && <img data-testid={selectors.pages.flowEvidenceImage} src={buildApiUrl(`/api/v1/evidence/${encodeURIComponent(ref.id)}`, { baseUrl: API_BASE })} alt={t(strings.pages.flows.retainedEvidenceAlt, { id: ref.id })} className="mt-2 max-h-80 w-auto rounded border" />}
                    {ref.kind === "video" && <><p className="text-sm">{t(ref.audio_track_coverage === "some_chapters" ? strings.pages.flows.audioTrackPartial : ref.audio_track_present === true ? strings.pages.flows.audioTrackPresent : ref.audio_track_present === false ? strings.pages.flows.audioTrackAbsent : strings.pages.flows.audioTrackUnknown)}</p><video controls preload="metadata" aria-label={t(strings.pages.flows.retainedEvidenceAlt, { id: ref.id })} src={buildApiUrl(`/api/v1/evidence/${encodeURIComponent(ref.id)}`, { baseUrl: API_BASE })} className="mt-2 max-h-80 w-auto rounded border" /></>}
                  </div>
                ))}
              </div>
            ) : <p className="text-app-muted-foreground">{t(strings.pages.flows.noRun)}</p>}
          </CardContent>
        </Card>
      </div>
    </section>
  );
}
