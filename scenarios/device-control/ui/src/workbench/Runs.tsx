import ReleaseReport from "./ReleaseReport";
import { evidenceLink, receiptPath, useReleaseRuns } from "./releases";
import { useListFilters } from "./useListFilters";
import { RunErasure } from "./RunErasure";
import { JourneyDiagnostics, PendingChecks } from "./JourneyDiagnostics";
import { EnvironmentSummary } from "./Environment";
import { environmentOf, offlineAtFailure } from "./conditions";
import { selectors } from "@/consts/selectors";
import { useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ActionType } from "@vrooli/proto-types/browser-automation-studio/v1/actions/action_pb";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { ExecutionStatus, StepStatus } from "@vrooli/proto-types/browser-automation-studio/v1/base/shared_pb";
import type { Execution } from "@vrooli/proto-types/browser-automation-studio/v1/execution/execution_pb";
import { Activity, ArrowLeft, CalendarClock, CheckCircle2, ChevronRight, Globe, MonitorSmartphone, Pencil, Play, ShieldCheck, Smartphone, Square } from "lucide-react";
import { Link, useLocation, useSearchParams } from "react-router-dom";
import { useTranslation } from "@/i18n";
import { Failure, Loading, Sheet } from "@/components/Feedback";
import { executionActive as alive, useExecutionHistory, useTimeline, executions, getReport, keys, useDeviceRuns, useOrigins, useWorkflows } from "./api";
import { NativeSteps, NativeEvidence } from "./NativeReport";
import { combinedStatus, statusKey } from "./runStatus";
import { GuestResult } from "./GuestCheck";
import { JobReport } from "./JobReport";
import { jobKinds, useJobRuns } from "./jobs";
import { nameOf, deviceLabel } from "./model";
import { elapsedTime, failedTimelineEntry, reportTitle } from "./failure";
import { RunFailure, RunID } from "./RunFailure";
import { Badge, Pages } from "./common";
import { useVerifications } from "./checks";
import { Evidence } from "./Evidence";
import { NewCheck, Verification } from "./Verification";

const timestamp = (e: Execution) => {
  const stamp = e.startedAt ?? e.createdAt;
  return stamp ? timestampDate(stamp).getTime() : 0;
};
function enumLabel(values: Record<number, string>, value: number) {
  return (values[value] ?? "unknown").toLowerCase();
}
const state = (e: Execution) => enumLabel(ExecutionStatus, e.status);
const perPage = 30;
type Entry = { id: string; status: string; name: string; detail: string; date: number; key: "releaseRun" | "job" | "run" | "execution" | "verification" };
const categories = { releaseRun:"releaseChecks", run: "deviceRuns", execution: "browserRuns", verification: "verifications", job:"scheduledReviews" } as const;
const glyphs = { releaseRun: MonitorSmartphone, run: Smartphone, execution: Globe, verification: ShieldCheck, job:CalendarClock };

function History() {
  const { t, i18n } = useTranslation("workbench");
  const { params, update, clear } = useListFilters();
  const [adding, setAdding] = useState(false);
  const route:unknown=useLocation().state;
  const erased=!!route&&typeof route==="object"&&"erased" in route&&route.erased===true;
  const jobs = useJobRuns();
  const paired = useReleaseRuns();
  const device = useDeviceRuns(), checks = useVerifications(), project = useWorkflows(), links = useOrigins();
  const browser = useExecutionHistory();
  const q = params.get("q") ?? "", category = params.get("kind") ?? "";
  const rows = useMemo(() => {
    const projectNames = new Map(project.data?.map(w => [w.id, w.name]));
    const rows: Entry[] = [];
    const joined = new Set((browser.data ?? []).map(r => links.data?.get(r.executionId)?.after?.run_id));
    const linkedWeb = new Set<string>();
    for(const job of jobs.data??[]) if(job.spec.kind==="browser" && job.result.execution_id) linkedWeb.add(job.result.execution_id);
    for (const r of paired.data ?? []) {
      if(r.run_id)joined.add(r.run_id);
      if(r.execution_id)linkedWeb.add(r.execution_id);
      rows.push({key:"releaseRun",id:r.id,name:r.check.name,detail:[t(r.check.device_first?"deviceToBrowser":"browserToDevice"),
        t("version",{value:r.check.version}),deviceLabel(r.device_id)].join(" · "),status:r.status,date:r.started_at});
    }
    for (const r of device.data ?? []) if (category === "run" || !joined.has(r.id)) rows.push({ key: "run", id: r.id, name: reportTitle(r.name,"device"), detail: deviceLabel(r.device_id), status: r.status, date: r.started_at });
    for (const r of browser.data ?? []) if (category==="execution"||!linkedWeb.has(r.executionId)) rows.push({ key: "execution", id: r.executionId,
      name: reportTitle(projectNames.get(r.workflowId) ?? links.data?.get(r.executionId)?.name),
      detail: links.data?.get(r.executionId)?.after ? t("afterTitle") : r.currentStep || t("browser"),
      status: combinedStatus(state(r),links.data?.get(r.executionId)?.after,links.data?.get(r.executionId)?.quality), date: timestamp(r) });
    for (const r of checks.data ?? []) rows.push({key:"verification", id:r.id, name:r.url, detail: t("verification"), status:r.status, date:Date.parse(r.started_at)});
    for (const r of jobs.data ?? []) rows.push({key:"job", id:r.id, name:r.spec.name,
      detail:[t(jobKinds[r.spec.kind]), r.spec.device_id && deviceLabel(r.spec.device_id)].filter(Boolean).join(" · "),
      status:r.status === "pending" ? "needsReview" : r.status, date:r.due_at});
    return rows.sort((a,b) => b.date - a.date);
  }, [project.data, device.data, browser.data, links.data, checks.data, jobs.data, paired.data, category, t]);
  const needle = q.trim().toLocaleLowerCase();
  const matches = rows.filter(r => {
    if (category && category !== r.key) return false;
    if (!needle) return true;
    const key=statusKey(r.status);
    return [r.id, r.name, r.status, key&&t(key), r.detail].join(" ").toLocaleLowerCase().includes(needle);
  });
  const offset = Math.max(0, Math.min((Math.ceil(matches.length / perPage) - 1) * perPage, Math.trunc(Number(params.get("offset"))) || 0));
  const shown = matches.slice(offset, offset + perPage);
  const stamp = useMemo(()=>new Intl.DateTimeFormat(i18n.language,{dateStyle:"short",timeStyle:"short"}),[i18n.language]);
  const owners = [browser, checks, device, jobs, paired];
  const busy = owners.some(owner => owner.isLoading);
  return <div className="stack">
    <div className="row wrap wb-history-title">
      <div className="grow"><h1>{t("runs")}</h1><p className="muted">{t("runsIntro")}</p></div>
      <button className="primary" onClick={() => setAdding(true)}><ShieldCheck size={17}/>{t("useSample")}</button>
    </div>
    {erased&&<p role="status" className="row wb-erased"><CheckCircle2 size={18}/>{t("erased")}</p>}
    <div className="wb-runfilters">
      <div className="strip wb-desktop">
        <button className="ghost" aria-pressed={!category} onClick={() => update("kind", "")}>{t("allRuns")}</button>
        {Object.entries(categories).map(([key, name]) => <button className="ghost" key={key} aria-pressed={category === key} onClick={() => update("kind", key)}>{t(name)}</button>)}
      </div>
      <select className="wb-mobile" aria-label={t("runCategory")} value={category} onChange={e=>update("kind",e.target.value)}>
        <option value="">{t("allRuns")}</option>
        {Object.entries(categories).map(([key,name])=><option key={key} value={key}>{t(name)}</option>)}
      </select>
      <input type="search" aria-label={t("runSearch")} placeholder={t("runSearch")} value={q} onChange={e => update("q", e.target.value)} />
    </div>
    {busy && <Loading />}
    <Failure error={paired.error} heading={t("releaseChecks")} retry={() => void paired.refetch()}/>
    <Failure error={jobs.error} heading={t("scheduledReviews")} retry={() => void jobs.refetch()}/>
    <Failure error={checks.error} heading={t("verifications")} retry={() => void checks.refetch()} />
    <Failure error={browser.error} heading={t("browserRuns")} retry={() => void browser.refetch()} />
    <Failure error={device.error} heading={t("deviceRuns")} retry={() => void device.refetch()} />
    <Failure error={links.error} heading={t("drafts")} retry={() => void links.refetch()} />
    {(shown.length>0 || !busy&&!owners.some(owner=>owner.error))&&<div className="panel wb-list">
      {shown.map(item => {
        const next = new URLSearchParams(params);
        next.set(item.key, item.id);
        const Icon = glyphs[item.key];
        return <div className="wb-entry" key={item.key + item.id}>
          <Link to={"/runs?" + next.toString()} className="row grow">
            <span className="wb-glyph"><Icon size={18}/></span>
            <span className="grow"><strong>{item.name}</strong>
              <small className="wb-run-detail"><bdi>{item.detail}</bdi>
                {item.date ? <time dateTime={new Date(item.date).toISOString()}>{stamp.format(item.date)}</time> : t("unknown")}
              </small></span>
            <Badge status={item.status} /><ChevronRight className="back-arrow" size={17}/>
          </Link>
        </div>;
      })}
      {!shown.length && !busy && <section className="blank">
        <Activity size={28} /><h2>{t(rows.length ? "noMatches" : "noRuns")}</h2>
        {rows.length ? <button onClick={clear}>{t("clear")}</button> :
          <Link className="button primary" to="/library">{t("library")}</Link>}
      </section>}
    </div>}
    <Pages first={offset} shown={shown.length} total={matches.length} update={delta => update("offset", String(offset + delta * perPage))} />
    {adding && <NewCheck close={() => setAdding(false)} />}
  </div>;
}

function DeviceReport({ id }: { id: string }) {
  const { t, i18n } = useTranslation("workbench");
  const [params] = useSearchParams();
  const report = useQuery({
    queryKey: [...keys.runs, id], queryFn: ({ signal }) => getReport(id, signal), retry: false,
    refetchInterval: q => q.state.data?.status === "running" ? 2000 : false,
  });
  const r = report.data;
  if (!r) return report.error ? <Failure error={report.error} retry={() => void report.refetch()} /> : <Loading />;
  const failedStep = r.summary?.steps.find(step => step.status === "failed")?.id;
  const repair = "/library?program=" + r.program_id + "&revision="+String(r.version) + evidenceLink(params.get("paired")) + (failedStep ? "&step=" + encodeURIComponent(failedStep) : "");
  return <>
    <div className="row wrap wb-report-title">
      <div className="grow"><h1>{reportTitle(r.name,"device")}</h1><p className="muted">{deviceLabel(r.device_id)} · {t("version", { value: r.version })}</p></div>
      <Link className="button primary" data-testid={selectors.pages.repairDraft} to={repair}>{r.status === "failed" ? <Pencil size={16}/> : <Play size={16}/>}{t(r.status === "failed" ? "repair" : "rerun")}</Link>
    </div>
    <div className="wb-split">
      <div className="panel">
        <h2>{t("timeline")}</h2>
        <NativeSteps summary={r.summary} running={r.status === "running"}/>
      </div>
      <div className="stack">
        <aside className="wb-hero stack">
          <span className="eyebrow">{t("deviceRuns")}</span><div><Badge status={r.status} /></div>
          <strong>{new Date(r.started_at).toLocaleString(i18n.language)}</strong>
          {r.finished_at && <p>{elapsedTime(r.finished_at-r.started_at,i18n.language)}</p>}
          {r.summary?.steps.length ? <span>{t(r.summary.steps.length === 1 ? "stepSingle" : "stepCount",{value:r.summary.steps.length})}</span> : null}
        </aside>
        <details className="panel wb-details"><summary>{t("diagnostics")}</summary><RunID id={r.execution_id ?? r.id}/>
          <div className="wb-report-step"><small>{t("device")}</small><code dir="ltr">{r.device_id}</code></div>
        </details>
        <NativeEvidence summary={r.summary}/>
      </div>
    </div>
  </>;
}

type ReportTab="checks"|"timeline"|"diagnostics"|"evidence";
function BrowserReport({ id,back }: { id: string;back:string }) {
  const { t, i18n } = useTranslation("workbench");
  const cache = useQueryClient();
  const [stopping, setStopping] = useState(false);
  const [selected, show] = useState<ReportTab>();
  const links = useOrigins(id);
  const origin = links.data?.get(id);
  // GetExecution joins every owner, including the independent cold loads.
  // Until the checks settle, read browser progress from the timeline instead.
  const checking = origin?.quality==="pending";
  const project = useWorkflows(!origin && !links.isLoading);
  const [params] = useSearchParams();
  const report = useQuery({
    queryKey: [...keys.executions, id], retry: false, enabled: !links.isLoading && !checking,
    queryFn: async ({signal}) => {
      const { execution } = await executions.getExecution({ executionId: id }, {signal});
      if (!execution) throw new Error(t("noReceipt"));
      return execution;
    },
    refetchInterval: q => alive(q.state.data) ? 2000 : false,
  });
  const run = report.data;
  const data = useTimeline(id,checking ? ExecutionStatus.RUNNING : run?.status);
  const stop = useMutation({
    mutationFn: () => executions.stopExecution({ executionId: id }),
    onSuccess: () => {
      setStopping(false);
      void cache.invalidateQueries({queryKey:keys.executions});
      void cache.invalidateQueries({queryKey:keys.origins});
    },
  });
  const stopButton = <button className="danger" disabled={stop.isPending} onClick={() => setStopping(true)}><Square size={17}/>{t("stop")}</button>;
  const stopPrompt = stopping && <Sheet title={t("stopping")} close={() => setStopping(false)}>
    <Failure error={stop.error} /><button className="danger" disabled={stop.isPending} onClick={() => stop.mutate()}>{t("stop")}</button>
  </Sheet>;
  if (checking) {
    const timeline=data.data;
    return <>
      <div className="row wrap wb-report-title">
        <div className="grow"><h1>{reportTitle(origin.name)}</h1>
          <p className="muted">{t("version",{value:origin.version})}</p>
        </div>
        {stopButton}
      </div>
      <div className="wb-split">
        <section className="stack panel">
          <h2>{t("checks")}</h2>
          <PendingChecks origin={origin}/>
          <Failure error={links.error} retry={()=>void links.refetch()}/>
          {timeline?.entries.map((step,i)=><div key={step.id} className="row item wb-report-row">
            <small>{i+1}</small>
            <strong className="grow wb-report-step">{origin.labels?.[step.nodeId??""] || step.action?.metadata?.label || nameOf(step.action?.params.case??"")}</strong>
            <Badge status={enumLabel(StepStatus,step.aggregates?.status??StepStatus.UNSPECIFIED)}/>
          </div>)}
        </section>
        <aside className="wb-hero stack">
          <span className="eyebrow">{t("browserRuns")}</span>
          {timeline?.status ? <div className="row wrap"><span>{t("browserSteps")}</span><Badge status={enumLabel(ExecutionStatus,timeline.status)}/></div> : null}
          <div className="row wrap"><span>{t("checks")}</span><Badge status="pending"/></div>
        </aside>
      </div>
      {stopPrompt}
    </>;
  }
  if (!run) return report.error ? <Failure error={report.error} retry={() => void report.refetch()} /> : <Loading />;
  const workflow = origin ? undefined : project.data?.find(w => w.id === run.workflowId);
  const labels = new Map(Object.entries(origin?.labels ?? {}));
  if (workflow?.version === run.workflowVersion) {
    for (const node of workflow.flowDefinition?.nodes ?? []) {
      const label=node.action?.metadata?.label?.trim();
      if (label && !label.includes("{{")) labels.set(node.id,label);
    }
  }
  const entries = data.data?.entries ?? [];
  const failed = run.status === ExecutionStatus.FAILED;
  const failure = run.error || run.result?.error;
  const failedEntry = failedTimelineEntry(entries, failure);
  const tab = selected ?? (params.get("tab")==="evidence" ? "evidence" : origin?.quality && !failed ? "checks" : "timeline");
  const tabs: ReportTab[] = ["timeline","diagnostics","evidence"];
  if (origin?.quality) tabs.unshift("checks");
  const broken = failedEntry?.nodeId;
  const target = workflow ? "workflow=" + workflow.id : origin ? "program=" + origin.program_id + "&revision="+String(origin.version) : "";
  const repair = "/library?" + target + evidenceLink(params.get("paired")) + (broken ? "&step=" + encodeURIComponent(broken) : "");
  const steps = entries.map((entry, index) => {
    const kind = entry.action?.params.case || (entry.action?.type ? enumLabel(ActionType,entry.action.type) : "");
    const title = labels.get(entry.nodeId ?? "") || entry.action?.metadata?.label || nameOf(kind) || t("selectStep", {value:index + 1});
    const image = entry.telemetry?.screenshot;
    const screenshot = image?.url.startsWith("/api/v1/browser/screenshots/" + id + "/") ? image : undefined;
    return { entry, title, action:nameOf(kind), screenshot, number: index + 1 };
  });
  const images = steps.flatMap(step => step.screenshot ? [{ ...step, img: step.screenshot }] : []);
  const start = timestamp(run);
  const elapsed = run.completedAt && start ? timestampDate(run.completedAt).getTime() - start : undefined;
  const auditTime=origin?.checks?.lighthouse?.duration_ms;
  const environment=environmentOf(run.parameters?.browserProfile);
  const stepIds=steps.map(step=>step.entry.nodeId);
  const conditions=environment?.simulation;
  const configured = run.parameters?.artifactConfig;
  const profile = configured?.profile;
  const networkOff = profile === "custom" ? !configured?.collectNetworkEvents :
    ["none", "minimal", "standard", "validation", "checkpoints"].includes(profile ?? "");
  const consoleOff = profile === "custom" ? !configured?.collectConsoleLogs :
    ["none", "minimal", "validation", "checkpoints"].includes(profile ?? "");
  const failedStep = steps.find(step => step.entry === failedEntry);
  return <>
    <div className="row wrap wb-report-title">
      <div className="grow"><h1>{reportTitle(workflow?.name || origin?.name)}</h1>
        <p className="muted">{workflow && run.workflowVersion ? t("version", {value:run.workflowVersion}) : origin ? t("version", {value:origin.version}) : t("browser")} · {start ? new Date(start).toLocaleString(i18n.language, {dateStyle:"medium", timeStyle:"short"}) : t("unknown")}</p>
      </div>
      {alive(run) ? stopButton :
        target && <Link className="button primary" data-testid={selectors.pages.repairDraft} to={repair} state={{ environment,validation:origin?.checks?.plan }}>{failed ? <Pencil size={16}/> : <Play size={16}/>}{t(failed ? "repair" : "rerun")}</Link>}
    </div>
    {origin?.after && <GuestResult after={origin.after} browserStatus={state(run)} />}
    {failed && !data.isLoading && <RunFailure offline={offlineAtFailure(conditions,stepIds,failedEntry ? entries.indexOf(failedEntry) : -1)} executionId={run.executionId} failed={failedStep} error={failure || ""} origin={origin} workflow={workflow} version={run.workflowVersion} />}
    <div className="segments wb-report-tabs">{tabs.map(k =>
      <button key={k} className="ghost" aria-pressed={tab===k} onClick={() => show(k)}>{t(k)}</button>)}</div>
    <div className="wb-split">
      <section className="panel stack">
        <h2>{t(tab)}</h2>
        {!workflow && <Failure error={links.error} heading={t("drafts")} retry={() => void links.refetch()} />}
        {params.has("unlinked") && !origin && <p className="wb-hint">{t("unlinked")}</p>}
        {origin && origin.latest_version !== origin.version && <p className="wb-hint">{t("latestDraftOnly")}</p>}
        {workflow && !!run.workflowVersion && workflow.version !== run.workflowVersion && <p className="wb-hint">{t("unsupportedRevision")}</p>}
        {data.isLoading && <Loading />}<Failure error={data.error} retry={() => void data.refetch()} />
        {tab==="checks" && origin && <JourneyDiagnostics origin={origin} labels={new Map([...steps.map(s=>[s.entry.nodeId??"",s.title] as const),...labels])} environment={environment}/>}
        {tab === "timeline" && <>
          {steps.map(({entry:e, title, action, number, screenshot}) => <div className="row item wb-report-row" key={e.id}>
            <small>{number}</small>
            <div className="grow wb-report-step"><strong>{title}</strong>
              {e.nodeId && e.nodeId===conditions?.offlineNodeId && <small>{t("dropHere")}</small>}
              {e.nodeId && e.nodeId===conditions?.onlineNodeId && <small>{t("resumeHere")}</small>}
              <small>{[title!==action && action,e.durationMs!==undefined && elapsedTime(e.durationMs,i18n.language)].filter(Boolean).join(" · ")}</small></div>
            <Badge status={enumLabel(StepStatus,e.aggregates?.status ?? StepStatus.UNSPECIFIED)} />
            {screenshot && <Evidence title={title} src={screenshot.url} compact />}
          </div>)}
          {!entries.length && !data.isLoading && <p className="muted">{t("noStepsReported")}</p>}
        </>}
        {tab === "diagnostics" && <>
          <RunID id={run.executionId} />
          {origin?.quality&&<small>{t("diagnosticPrivacy")}</small>}
          {failure && <div className="stack"><h3>{t("failureDetails")}</h3><pre dir="auto" className="wb-code">{failure}</pre></div>}
          <p>{t("networkEvents")} · {networkOff ? t("notCollected") : entries.reduce((sum, e) => sum + (e.aggregates?.networkEventCount ?? 0), 0)}</p>
          <p>{t("consoleLogs")} · {consoleOff ? t("notCollected") : entries.reduce((sum, e) => sum + (e.aggregates?.consoleLogCount ?? 0), 0)}</p>
          {steps.map(({entry,title,number}) => <div key={entry.id} className="item wb-report-step">
            <strong>{number} · {title}</strong><small>{entry.nodeId || entry.id}</small>
          </div>)}
          {data.data?.logs.map(log => <pre className="wb-code" key={log.id}>{log.message}</pre>)}
        </>}
        {tab === "evidence" && (images.length ? images.map(({img,title,number}) => <div className="row item" key={number}>
          <span className="grow wb-report-step"><strong>{number} · {title}</strong><small>{img.width} × {img.height}</small></span>
          <Evidence title={title} src={img.url} />
        </div>) : <p>{t("noEvidence")}</p>)}
        {tab==="evidence" && [ExecutionStatus.COMPLETED,ExecutionStatus.FAILED,ExecutionStatus.CANCELLED].includes(run.status)
          && origin?.quality!=="pending" && origin?.after?.status!=="pending" &&
          <RunErasure id={id} title={reportTitle(workflow?.name||origin?.name)} status={state(run)} back={back}/>}
      </section>
      <aside className="wb-hero stack">
        <span className="eyebrow">{t(origin?.after ? "afterTitle" : "browserRuns")}</span>
        {origin?.quality ? <div className="row wrap"><span>{t("browserSteps")}</span><Badge status={state(run)}/></div> :
          <h2><Badge status={combinedStatus(state(run),origin?.after)} /></h2>}
        {origin?.quality&&<div className="row wrap"><span>{t("checks")}</span><Badge status={origin.quality}/></div>}
        {!!steps.length && <strong>{origin?.after && t("browser")+" · "}{t((steps.length) === 1 ? "stepSingle" : "stepCount", {value:steps.length})}</strong>}
        {elapsed !== undefined && <p>{t(origin?.after || auditTime ? "browserTime" : "elapsed")} · {elapsedTime(elapsed,i18n.language)}</p>}
        {auditTime!==undefined && <p>{t("lhDuration")} · {elapsedTime(auditTime,i18n.language)}</p>}
        {environment && <EnvironmentSummary value={environment} ids={stepIds}/>}
        {alive(run) && run.currentStep && <p>{run.currentStep}</p>}
        {run.triggerMetadata?.scheduleId && <Link className="button" to={"/schedules?schedule=" + encodeURIComponent(run.triggerMetadata.scheduleId)}>{t("schedule")}</Link>}
      </aside>
    </div>
    {stopPrompt}
  </>;
}

export default function Runs() {
  const { t } = useTranslation("workbench");
  const [params] = useSearchParams();
  const job = params.get("job");
  const release = params.get("releaseRun"), pair = params.get("paired");
  const device = params.get("run"), execution = params.get("execution"), verification = params.get("verification");
  const occurrence=execution===params.get("occurrence") ? execution : undefined;
  const preserved = new URLSearchParams(params);
  for (const key of Object.keys(categories)) preserved.delete(key);
  preserved.delete("unlinked");
  preserved.delete("tab");
  preserved.delete("paired");
  preserved.delete("occurrence");
  const back = pair ? receiptPath(pair) : occurrence ? "/runs?job="+encodeURIComponent(occurrence) : "/runs?" + preserved.toString();
  if (verification) return <div data-testid={selectors.pages.runReport}><Verification id={verification} back={back} /></div>;
  if (!release && !job && !device && !execution) return <History />;
  return <div className="stack" data-testid={selectors.pages.runReport}>
    <div><Link className="button ghost" to={back}><ArrowLeft className="back-arrow" size={17} />{t(pair?"releaseOpen":occurrence?"scheduledRun":"allRuns")}</Link></div>
    {release ? <ReleaseReport key={release} id={release} back={back}/> : job ? <JobReport key={job} id={job}/> : device ? <DeviceReport key={device} id={device} /> : execution && <BrowserReport key={execution} id={execution} back={pair?"/runs":back}/>}
  </div>;
}
