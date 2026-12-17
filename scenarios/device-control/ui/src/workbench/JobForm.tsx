import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { ShieldCheck } from "lucide-react";
import { DeviceControlApiError } from "@/api/client";
import { Failure, Loading } from "@/components/Feedback";
import { useTranslation } from "@/i18n";
import { useLibrary, useWorkflows } from "./api";
import { cronFor, initialTiming } from "./calendar";
import { Targets } from "./Review";
import { TimingFields, TimingPreview } from "./ScheduleTiming";
import { Numeric } from "./StepControls";
import { actions, cancellationMicros, goals, priorities, jobIcons, jobKeys, jobKinds, saveJob, useJobs, type ArchivedSchedule, type Job, type JobKind, type JobSpec } from "./jobs";

const kinds = ["browser","action","device","suite","goal"] as const;

function ScheduleKinds({ kind }: { kind: JobKind }) {
  const { t } = useTranslation("workbench");
  return <nav className="wb-kinds" aria-label={t("whatToRun")}>
    {kinds.map(k => {
      const Icon = jobIcons[k];
      return <Link key={k} aria-current={kind === k ? "page" : undefined} to={"/schedules?new=1&type=" + k}>
        <Icon size={17}/>{t(jobKinds[k])}
      </Link>;
    })}
  </nav>;
}

export function JobForm({ kind, asset, version, existing, archived }: { kind: JobKind; asset?: string; version?: number; existing?: Job; archived?:ArchivedSchedule }) {
  const { t } = useTranslation("workbench");
  const cache = useQueryClient(), navigate = useNavigate();
  // A background refresh must never upgrade an editor's chosen source revision.
  const [original] = useState(existing);
  const saved = original?.spec;
  const [params] = useSearchParams();
  const [priority, setPriority] = useState<JobSpec["priority"]>(saved?.priority ?? (!saved && kind === "suite" && params.get("goal") === "priority" ? "first_visit" : undefined));
  const browser = kind==="browser", observer=browser || kind==="suite";
  const pinned = observer || kind === "device";
  const [project,setProject]=useState(browser && (saved?.source==="project" || !!archived || params.get("source")==="project"));
  const library = useLibrary(pinned && !project);
  const workflows = useWorkflows(project);
  const [name, rename] = useState(saved?.name ?? archived?.name ?? "");
  const [timing, setTiming] = useState(() => {
    if (archived) {
      const prior=initialTiming(archived.expression,archived.timezone);
      if (prior.cadence!=="custom") return prior;
    }
    return initialTiming(saved?.expression,saved?.timezone);
  });
  const expression = cronFor(timing);
  const [device, setDevice] = useState(saved?.device_id);
  const [action, setAction] = useState<keyof typeof actions>(saved?.action ?? "screenshot");
  const [goal, setGoal] = useState<keyof typeof goals>(saved?.goal ?? "return_home");
  const [launcher, setLauncher] = useState(saved?.goal === "return_home" ? saved.expected ?? "" : "");
  const expected = goal === "return_home" ? launcher.trim() : "com.android.settings";
  const access = useJobs(observer);
  const [automatic, setAutomatic] = useState(saved?.approval === "local_observer");
  const [days, setDays] = useState(saved?.approval_days ?? 30);
  const monitor = observer && automatic && !priority;
  const [limit, setLimit] = useState(saved?.limit ?? 5);
  const [seconds, setSeconds] = useState(saved?.seconds ?? (kind === "suite" ? 90 : browser ? 45 : 15));
  const [steps, setSteps] = useState(saved?.steps ?? (kind === "goal" ? 2 : 8));
  const [failure, setFailure] = useState<JobSpec["failure"]>(saved?.failure ?? "pause");
  const [missed, setMissed] = useState<JobSpec["missed"]>(saved?.missed ?? "skip");
  const choices = project ? (workflows.data??[]).map(({id,version,name,flowDefinition})=>({id,version,name,step_count:flowDefinition?.nodes.length??0})) :
    (kind === "suite" ? library.data?.suites : library.data?.programs.filter(p => p.kind === kind)) ?? [];
  const options=project?workflows:library;
  const [chosen, setChosen] = useState({ id:saved?.asset_id ?? asset ?? "", version:saved?.version ?? version });
  const source = choices.find(item => item.id === chosen.id);
  // A deep link may arrive before its source list. Bind once on initial load.
  if (source && chosen.version === undefined) setChosen({id:source.id,version:source.version});
  const changed = !!source && source.version !== chosen.version;
  const count = source && ("step_count" in source ? source.step_count : source.case_ids.length);
  const target = device ?? (source && "device_id" in source && typeof source.device_id==="string" ? source.device_id : "");
  const label = kind === "action" ? t(actions[action]) : kind === "goal" ? t(goals[goal]) : source?.name;
  const title = name.trim() || label || "";
  const spec: JobSpec = {
    kind, name:title, expression, timezone:timing.zone, limit, seconds, steps:kind === "action" ? 1 : steps,
    failure, missed, approval:monitor ? "local_observer" : "each", priority, spend_micros:priority ? cancellationMicros : 0,
    ...(monitor && { approval_days:days }),
    ...(!observer && { device_id:target }),
    ...(browser && {source:project?"project" as const:"program" as const}),
    ...(kind === "action" && { action }),
    ...(kind === "goal" && { goal, expected }),
    ...(pinned && { asset_id:chosen.id, version:chosen.version }),
  };
  const valid = (!priority || (!!count && count >= 2 && seconds >= 60)) && (!(monitor || browser) || !!access.data?.can_monitor) && !!title && !!timing.time && (!pinned || !!count && count <= steps && !changed) &&
    (observer || !!target) && (kind !== "goal" || /^[A-Za-z][A-Za-z\d_]*(\.[A-Za-z][A-Za-z\d_]*)+$/.test(expected));
  const save = useMutation({
    mutationFn: () => saveJob(spec,original),
    onSuccess: job => {
      void cache.invalidateQueries({queryKey:jobKeys});
      navigate("/schedules?schedule=" + encodeURIComponent(job.id), {replace:true});
    },
  });
  return <>
    <div className="row headline">
      <div className="grow"><h1>{t(original ? "editSchedule" : "newSchedule")}</h1><p>{t("chooseTiming")}</p></div>
      <Link className="button" to="/schedules">{t("cancel")}</Link>
    </div>
    {!original && !archived && <ScheduleKinds kind={kind}/>}
    <form className="wb-split wb-timing" onSubmit={e => {e.preventDefault(); if (valid && !save.isPending) save.mutate();}}>
      <div className="stack">
        <div className="panel stack">
          <h3 className="row"><span className="pill">1</span>{t("whatToRun")}</h3>
          {kind === "action" && <>
            <label className="field">{t("singleAction")}
              <select value={action} onChange={e => {
                const key = e.target.value;
                if (key === "home" || key === "back" || key === "screenshot") setAction(key);
              }}>
                {Object.entries(actions).map(([value,key]) => <option key={value} value={value}>{t(key)}</option>)}
              </select>
            </label>
            <small>{t(action === "screenshot" ? "redactionRequired" : "androidAction")}</small>
          </>}
          {kind === "goal" && <>
            <label className="field">{t("agentGoal")}
              <select value={goal} onChange={e => {
                const key = e.target.value;
                if (key === "return_home" || key === "open_display_settings" || key === "open_wifi_settings" || key === "open_accessibility_settings") setGoal(key);
              }}>
                {Object.entries(goals).map(([value,key]) => <option key={value} value={value}>{t(key)}</option>)}
              </select>
            </label>
            <label className="field">{t("foregroundPackage")}<input dir="ltr" autoComplete="off" value={goal === "return_home" ? launcher : expected}
              maxLength={180} readOnly={goal !== "return_home"} required onChange={e => setLauncher(e.target.value)} /></label>
            <small>{t(goal === "return_home" ? "launcherHelp" : "settingsHelp")}</small>
            <small>{t("localGoalOnly")}</small>
            <Link className="button" to="/schedules?new=1&type=suite&goal=priority">{t("planReleaseCheck")}</Link>
          </>}
          {pinned && <>
            {archived && <aside className="wb-hint stack tight">
              <strong>{t("archivePolicy")}</strong>
              <bdi>{archived.expression} · {archived.timezone}</bdi>
              <small>{t("archiveTiming")}</small>
            </aside>}
            {browser && <label className="field">{t("source")}
              <select value={project?"project":"program"} onChange={e=>{
                setProject(e.target.value==="project");
                setChosen({id:"",version:undefined});
              }}>
                <option value="program">{t("library")}</option>
                <option value="project">{t("project")}</option>
              </select>
            </label>}
            {options.isLoading && <Loading/>}
            <Failure error={options.error} retry={() => void options.refetch()}/>
            <label className="field">{t("savedVersion")}
              <select value={source?.id ?? ""} onChange={e => {
                const id = e.target.value;
                setChosen({id,version:choices.find(item => item.id === id)?.version}); setDevice(undefined);
              }}>
                <option value="">{t(project?"chooseWorkflow":"chooseSaved")}</option>
                {choices.map(item => <option value={item.id} key={item.id}>{item.name} · {t("version",{value:item.version})}</option>)}
              </select>
            </label>
            {changed && <div className="stack wb-hint">
              {t("jobSourceChanged")}
              <button type="button" onClick={() => setChosen({id:source.id,version:source.version})}>{t("useCurrentVersion")}</button>
            </div>}
            {!source && chosen.id && !options.isLoading && <small role="status" className="wb-hint">{t("jobSourceChanged")}</small>}
            <small>{t(browser ? "browserCheckRules" : kind === "suite" ? "suiteRules" : "nativeRules")}</small>
            {source && <Link to={"/library?" + (project ? "workflow" : kind === "suite" ? "suite" : "program") + "=" + source.id}>{t("review")} · {source.name}</Link>}
            {!choices.length && !options.isLoading && <Link className="button" to="/library">{t("library")}</Link>}
          </>}
          {kind === "suite" && <>
            <label className="field">{t("releaseGoal")}
              <select value={priority ?? ""} onChange={e => {
                const key = e.target.value;
                if (key === "first_visit" || key === "key_action" || key === "troubleshooting") {
                  setPriority(key); setAutomatic(false); setSeconds(value => Math.max(value,60));
                } else setPriority(undefined);
              }}>
                <option value="">{t("allChecks")}</option>
                {Object.entries(priorities).map(([value,key]) => <option key={value} value={value}>{t(key)}</option>)}
              </select>
            </label>
            {priority && <>
              <p>{t("priorityHelp")}</p>
              {count !== undefined && count < 2 && <small className="wb-hint">{t("twoRoutes")}</small>}
            </>}
          </>}
          {!observer && <Targets value={target} change={setDevice}/>}
          <label className="field">{t("name")}<input maxLength={80} value={name} placeholder={label} onChange={e => rename(e.target.value)}/></label>
        </div>
        <TimingFields timing={timing} setTiming={setTiming}/>
        <div className="panel stack">
          <h3 className="row"><span className="pill">3</span>{t("limitsTitle")}</h3>
          {observer && <>
            <div className="wb-fields">
              <label className="field">{t("approvalPolicy")}
                <select disabled={!!priority} value={spec.approval} onChange={e => setAutomatic(e.target.value === "local_observer")}>
                  <option value="each">{t("approvalEach")}</option>
                  <option value="local_observer" disabled={!access.data?.can_monitor}>{t("monitor")}</option>
                </select>
              </label>
              {monitor && <label className="field">{t("allowFor")}
                <select value={days} onChange={e => setDays(Number(e.target.value))}>
                  {[7,30,90].map(value => <option key={value} value={value}>{t("monitorDays",{value})}</option>)}
                </select>
              </label>}
            </div>
            {monitor && <p>{t(browser ? "checkPageSafety" : "monitorRules")}</p>}
            {!priority && access.data && !access.data.can_monitor && <small>{t("privateMonitor")}</small>}
            <Failure error={access.error}/>
          </>}
          <div className="wb-fields">
            <Numeric label={t(monitor ? "checkLimit" : "totalReviews")} value={limit} min={1} max={90} change={setLimit}/>
            <Numeric label={t("maxSeconds")} value={seconds} min={priority ? 60 : 1} max={90} change={setSeconds}/>
            {kind !== "action" && <Numeric label={t(kind === "suite" ? "maxCases" : "maxSteps")} value={steps} min={browser ? 2 : 1} max={browser ? 32 : 8} change={setSteps}/>}
          </div>
          {!!count && count > steps && <p className="wb-hint">{t("overBudget",{count})}</p>}
          <div className="wb-fields">
            <label className="field">{t("onFailure")}
              <select value={failure} onChange={e => setFailure(e.target.value === "continue" ? "continue" : "pause")}>
                <option value="pause">{t("pause")}</option><option value="continue">{t(monitor ? "keepChecking" : "nextReview")}</option>
              </select>
            </label>
            <label className="field">{t(monitor ? "missedCheck" : "onMissed")}
              <select value={missed} onChange={e => setMissed(e.target.value === "skip" ? "skip" : "pause")}>
                <option value="skip">{t(monitor ? "skipCheck" : "skipOnce")}</option><option value="pause">{t("pause")}</option>
              </select>
            </label>
          </div>
          <small>{t(monitor ? "monitorLimits" : "reviewLimits")}</small>
        </div>
      </div>
      <aside className="panel stack wb-side">
        <TimingPreview timing={timing} expression={expression} title={title || t(jobKinds[kind])} limit={limit} days={monitor ? days : undefined}/>
        <strong className="row"><ShieldCheck size={18}/>{t(monitor ? "monitor" : "approvalEach")}</strong>
        <p>{t(monitor ? "monitorHint" : "approvalHint")}</p>
        <small>{t(priority ? "priorityCost" : "zeroSpend")}</small>
        {browser && <small>{t("browserCheckPrivacy")}</small>}
        {save.error instanceof DeviceControlApiError && ["unsupported_browser_check","unsupported_monitor"].includes(save.error.code) ?
          <p role="alert" className="wb-hint">{t(save.error.code==="unsupported_monitor" ? "automaticPageNeeded" : "browserCheckRules")}</p> :
          <Failure error={save.error}/>}
        <button className="primary" disabled={!valid || save.isPending}>{t(original ? "save" : "createPaused")}</button>
        <small>{t(original ? "resetLimit" : monitor ? "monitorPaused" : "onceHint")}</small>
      </aside>
    </form>
  </>;
}
