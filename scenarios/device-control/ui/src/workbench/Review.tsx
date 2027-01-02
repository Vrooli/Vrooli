import { scheduleBrowser } from "./jobs";
import { CheckSettings, CheckSummary } from "./CheckSettings";
import { stepsOnly, validChecks, type CheckPlan, type FrameChoice } from "./journeyChecks";
import { EnvironmentFields, EnvironmentSummary } from "./Environment";
import { needsPhone, validEnvironment } from "./conditions";
import type { BrowserEnvironment } from "./api";
import { selectors } from "@/consts/selectors";
import { useEffect, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { CheckCircle, Play, RefreshCw, ShieldCheck } from "lucide-react";
import { Link, useNavigate } from "react-router-dom";
import type { WorkflowSummary } from "@vrooli/proto-types/browser-automation-studio/v1/api/service_pb";
import { useSurfaces } from "@/api/surfaces";
import { useTranslation } from "@/i18n";
import { Failure, Loading } from "@/components/Feedback";
import { getSource, keys, reviewProgram, runBrowser, runDevice, workflows, type GuestCheck, type Launch, type Program } from "./api";
import { GuestSelection } from "./GuestCheck";
import { deviceLabel, deviceTarget, incomplete, nameOf, parameters, protectedInputs, recordedFrame, targetOf } from "./model";

type Source = Awaited<ReturnType<typeof getSource>>;
export function Targets({ value, change }: { value: string; change: (id: string) => void }) {
  const { t } = useTranslation("workbench");
  const inventory = useSurfaces();
  const devices = inventory.data?.surfaces.filter(s => s.device?.id) ?? [];
  const selected = devices.find(s => s.device?.id === value);
  const missing = !!value && !selected && !inventory.isLoading && !inventory.error;
  return <>
    <label className="field">{t("device")}
      <select value={value} onChange={e => change(e.target.value)}>
        <option value="">{t("chooseDevice")}</option>
        {value && !selected && <option value={value}>{deviceLabel(value)}</option>}
        {devices.map(s => <option value={s.device?.id} key={s.id}>{s.name} · {s.isolated ? s.id.slice(-8) : s.device?.id}</option>)}
      </select>
    </label>
    {selected?.isolated && <small>{t("temporaryDevice")}</small>}
    {selected?.driver && selected.driver !== "idle" && <small className="wb-hint">{t("releaseDevice")}</small>}
    {missing && <small className="wb-hint">{t("deviceGone")}</small>}
    {!inventory.error && <button className="ghost" type="button" disabled={inventory.isFetching} onClick={() => void inventory.refetch()}>
      <RefreshCw size={16}/>{t("refreshDevices")}
    </button>}
    {inventory.isLoading && <Loading />}
    <Failure error={inventory.error} retry={() => void inventory.refetch()} />
    {!devices.length && !inventory.isLoading && <Link className="button" to="/devices">{t("openDevices")}</Link>}
  </>;
}

export default function Review({ program, source, workflow, inspect, environment, changeEnvironment, validation, changeValidation }: {
  validation?: CheckPlan; changeValidation:(value?:CheckPlan)=>void;
  environment?: BrowserEnvironment; changeEnvironment:(value?:BrowserEnvironment)=>void;
  program: Program; source?: Source; workflow?: WorkflowSummary; inspect: (i: number) => void;
}) {
  const { t } = useTranslation("workbench");
  const navigate = useNavigate();
  const cache = useQueryClient();
  const [device, setDevice] = useState(program.device_id);
  const [profile, setProfile] = useState("minimal");
  const [evidence, chooseEvidence] = useState({
    collectScreenshots:true, collectConsoleLogs:false, collectNetworkEvents:false, collectExtractedData:false,
  });
  const [inputs, setInputs] = useState<Record<string, string>>({});
  const [approved, setApproved] = useState(false);
  const [visual, setVisual] = useState<FrameChoice>();
  const screenshots = profile==="minimal"||profile==="standard"||profile==="custom"&&evidence.collectScreenshots;
  const checks = visual?.approved ? {...(validation??stepsOnly),visual:visual.approved} : validation;
  const [after, setAfter] = useState<GuestCheck>();
  const localBrowser = program.kind === "browser" && !source && !workflow && !!program.id && program.version>0;
  const launch: Launch = { version: program.version, device_id: localBrowser ? "" : device, inputs,
    browser: localBrowser ? {profile, environment, validation:checks, after, ...(profile === "custom" ? evidence : {})} : undefined };
  const guestReady = !after || (!!after.program_id && !!after.device_id && after.version > 0 && profile !== "none");
  const names = parameters(program);
  const frames = program.kind === "device" ? [...new Set(program.definition.steps.map(recordedFrame).filter(Boolean))] : [];
  const needsFix = incomplete(program);
  const steps = program.kind === "browser" ? program.definition.nodes.map(n => ({
    id: n.id, kind: n.action?.params.case ?? "", target: targetOf(n), label:n.action?.metadata?.label?.trim(),
  })) : program.definition.steps.map(s => ({ id: s.id, kind: s.kind, target: deviceTarget(s), label:undefined }));
  const denied = source && (!source.asset.eligible || !source.project_root);
  const sensitive = program.kind === "browser" && protectedInputs(program.definition);
  const environmentReady = program.kind!=="browser" || validEnvironment(program.definition,environment);
  const checksReady = program.kind!=="browser" || !localBrowser || validChecks(program.definition,validation);
  const visualReady = !visual || (screenshots && !!visual.approved);
  const ready = visualReady && checksReady && environmentReady && guestReady && !denied && !sensitive && steps.length > 0 && !needsFix.length &&
    names.every(name => typeof inputs[name] === "string" && !!inputs[name]) && (program.kind === "browser" || !!device);
  const validate = useMutation({
    mutationFn: async () => {
      if (program.kind === "device" || localBrowser) {
        const result = await reviewProgram(program.id, launch);
        return { valid: !!result.approval && result.report.runnable && (!after || !!result.after_steps?.length), approval: result.approval,
          afterSteps: result.after_steps, auditRoute:result.audit_route,
          errors: result.report.gaps ?? [], warnings: result.report.warnings ?? [] };
      }
      const { result } = await workflows.validateWorkflow({ workflow: program.definition });
      if (!result) throw new Error(t("invalidDoc"));
      return {
        valid: result.valid && !result.errors.length, approval: undefined, afterSteps:undefined, auditRoute:undefined,
        errors: result.errors.map(e => [e.nodeId, e.message, e.hint].filter(Boolean).join(" · ")),
        // Unnamed steps already have localized action names in the editor, report and review.
        warnings: [...new Set(result.warnings.filter(e => e.code !== "WF_NODE_LABEL_MISSING").map(e => e.message))],
      };
    },
  });
  const receipt = validate.data?.approval;
  const [expired, markExpired] = useState<string>();
  const stale = receipt !== undefined && expired === receipt.id;
  useEffect(() => {
    if (!receipt) return;
    const timer = setTimeout(() => {
      markExpired(receipt.id);
      setVisual(v=>v&&{...v,approved:undefined});
      setApproved(false);
    }, Math.max(0, receipt.expires_at - Date.now()));
    return () => clearTimeout(timer);
  }, [receipt]);
  const execute = useMutation({
    mutationFn: async () => {
      if (!approved || !ready || !validate.data?.valid) throw new Error(t("reviewTest"));
      if (program.kind === "device" || localBrowser) {
        if (!validate.data.approval) throw new Error(t("reviewTest"));
        if (validate.data.approval.expires_at <= Date.now()) throw new Error(t("expiredReview"));
        if (localBrowser) {
          const link = await runBrowser(program.id, launch, validate.data.approval);
          if (link.program_id !== program.id || link.execution_id !== validate.data.approval.id || link.version !== program.version) {
            throw new Error(t("noReceipt"));
          }
          void cache.invalidateQueries({queryKey:keys.origins});
          if (after) void cache.invalidateQueries({queryKey:keys.runs});
          return "/runs?execution=" + encodeURIComponent(link.execution_id);
        }
        const result = await runDevice(program.id, launch, validate.data.approval);
        return "/runs?run=" + encodeURIComponent(result.id);
      }
      if (source) {
        const current = await getSource(source.asset.id);
        if (current.digest !== source.digest || !current.asset.eligible) throw new Error(t("sourceChanged"));
      }
      const initialStore = Object.fromEntries(Object.entries(inputs).map(([key, value]) =>
        [key, { kind: { case: "stringValue" as const, value } }]));
      // The custom owner profile defaults omitted switches to true, so every
      // collection choice is sent explicitly, including private diagnostics.
      const artifactConfig = profile === "custom" ? {
        profile, ...evidence, collectAssertions:true, collectDomSnapshots:false,
        collectCursorTrails:false, collectTelemetry:false,
      } : { profile };
      const options = { parameters: { initialStore, browserProfile:environment, projectRoot: source?.project_root, artifactConfig } };
      const result = workflow
        ? await workflows.executeWorkflow({ workflowId: workflow.id, workflowVersion: program.version, ...options })
        : await workflows.executeAdhocWorkflow({ flowDefinition: program.definition, metadata: { name: program.name }, ...options });
      if (!result.executionId) throw new Error(t("noReceipt"));
      return "/runs?execution=" + encodeURIComponent(result.executionId);
    },
    onSuccess: path => {
      void cache.invalidateQueries({ queryKey: program.kind === "device" ? keys.runs : keys.executions });
      navigate(path);
    },
    onError: () => { setApproved(false); validate.reset(); },
  });
  const clear = () => { setApproved(false); validate.reset(); setVisual(v=>v&&{...v,approved:undefined}); };
  const locked = validate.isPending || execute.isPending;
  return <div className="wb-split" data-testid={selectors.pages.review}>
    <div className="stack">
      {denied && <div className="stack">
        <p className="wb-hint">{t("scenarioGuard")}</p>
        {source.asset.kind === "case" && !source.asset.invalid && <Link className="button" to={"/library?suite=new&case="+source.asset.id}>{t("suiteFromCase")}</Link>}
      </div>}
      {sensitive && <p className="wb-hint">{t("sensitiveInput")}</p>}
      <fieldset className="panel stack" disabled={locked || !!denied || sensitive}>
        <h2>{t("target")}</h2>
        {program.kind === "device" ? <Targets value={device} change={id => { clear(); setDevice(id); }} /> :
          <><label className="field">{t("evidenceMode")}
            <select value={profile} onChange={e => { clear(); setProfile(e.target.value); }}>
              {(["none", "minimal", "standard"] as const).map(p => <option key={p} value={p}>{t(p)}</option>)}
              <option value="validation">{t("onFailureOnly")}</option>
              <option value="custom">{t("customEvidence")}</option>
            </select>
          </label>
          <small>{t(profile === "none" ? "noneEvidence" : profile === "standard" ? "standardEvidence" : profile === "validation" ? "onFailureHint" : profile === "custom" ? "customEvidenceHint" : "minimalEvidence")}</small>
          {profile === "custom" && <div className="wb-fields">
            {([["collectScreenshots","stepImages"],["collectConsoleLogs","consoleLogs"],
              ["collectNetworkEvents","networkEvents"],["collectExtractedData","extractedValues"]] as const).map(([key,label]) =>
              <label key={key} className="row"><input type="checkbox" checked={evidence[key]} onChange={e => {
                clear(); chooseEvidence({...evidence,[key]:e.target.checked});
              }} />{t(label)}</label>)}
          </div>}</>}
        <p className="muted">{t(program.kind === "device" ? "deviceBoundary" : "browserBoundary")}</p>
        {!!frames.length && <small className="wb-hint">{t("recordedFrame", {size:frames.join(" / ")})}</small>}
        {!!names.length && <>
          <h3>{t("inputs")}</h3><small>{t("inputHint", { example: "{{value}}" })}</small>
          {names.map(name => <label key={name} className="field">{name}
            <input autoComplete="off" value={typeof inputs[name] === "string" ? inputs[name] : ""} onChange={e => {
              clear(); setInputs({ ...inputs, [name]: e.target.value });
            }} /></label>)}
        </>}
      </fieldset>
      {program.kind === "browser" && !denied &&
        <EnvironmentFields flow={program.definition} value={environment} locked={locked || sensitive}
          change={value=>{clear();changeEnvironment(value);}}/>}
      {localBrowser && <CheckSettings
        visual={{program:program.id,version:program.version,screenshots,choice:visual,update:next=>{clear();setVisual(next);}}}
        flow={program.definition} value={validation} locked={locked || sensitive}
        change={value=>{clear();changeValidation(value);}}/>}
      {localBrowser && <fieldset className="panel stack" disabled={locked || sensitive}>
        <label className="row"><input type="checkbox" checked={!!after} onChange={e => {
          clear(); setAfter(e.target.checked ? {program_id:"",version:0,device_id:""} : undefined);
        }} />{t("afterBrowser")}</label>
        {after && profile === "none" && <p className="wb-hint">{t("afterEvidence")}</p>}
        {after && <GuestSelection value={after} change={item=>{clear();setAfter(item);}}/>}
      </fieldset>}
      <section className="panel">
        <h2>{t("checklist")}</h2>
        {steps.map((s, i) => <div key={s.id} className="item row">
          <small>{i + 1}</small>
          <div className="grow"><strong>{s.label || nameOf(s.kind)}</strong><p>{[s.label && nameOf(s.kind),s.target].filter(Boolean).join(" · ")}</p>
            {program.kind === "browser" && s.kind === "assert" && <small>
              {t(program.definition.nodes[i]?.executionSettings?.continueOnError ? "assertionContinue" : "assertionStop")}
            </small>}
          </div>
          <button className="ghost" disabled={locked} onClick={() => inspect(i)}>{t(needsFix.includes(i) ? "needsReview" : "details")}</button>
        </div>)}
        {validate.data?.afterSteps?.map((step,i) => <div key={"guest-"+step.id} className="item row">
          <small>{steps.length+i+1}</small>
          <div className="grow"><strong>{t("androidEmulator")} · {nameOf(step.kind)}</strong>
            <p>{[deviceTarget(step),recordedFrame(step)].filter(Boolean).join(" · ")}</p></div>
        </div>)}
      </section>
    </div>
    <aside className="stack wb-side">
      <div className="wb-hero stack">
        <span className="eyebrow">{t("runPreview")}</span><h2>{t(steps.length + (validate.data?.afterSteps?.length ?? 0) === 1 ? "stepSingle" : "stepCount", { value: steps.length + (validate.data?.afterSteps?.length ?? 0) })}</h2>
        <p>{program.kind === "device" ? deviceLabel(device) || t("chooseDevice") : t(after ? "afterTitle" : "browserRun")}</p>
        {after?.device_id && <small>{deviceLabel(after.device_id)} · {t("version",{value:after.version})}</small>}
        {environment && <EnvironmentSummary value={environment} ids={steps.map(step=>step.id)} />}
        {localBrowser && (validation||visual) && <div className="wb-condition-summary"><small>{t("checks")}</small>
          <p><CheckSummary plan={validation} visual={visual?.mode}/></p>
          {visual?.approved && <p>{t("checkVisual")} · {steps.find(s=>s.id===visual.step)?.label||visual.step} · {visual.approved.width} × {visual.approved.height}</p>}
          {validate.data?.auditRoute && <p>{t("lhReview",{route:validate.data.auditRoute.scenario+validate.data.auditRoute.path})}</p>}
        </div>}
        {program.kind==="browser" && program.id && !source && <Link className="button"
          to={scheduleBrowser(workflow?.id ?? program.id, program.version, !!workflow)}>{t("schedule")}</Link>}
      </div>
      <div className="panel stack">
        <h3>{t("validation")}</h3>
        {!validate.data && <p className="muted">{t("ownerValidation")}</p>}
        {!visualReady && <p className="wb-hint">{t(screenshots?"visualSelect":"visualNeedsFrames")}</p>}
        {!checksReady && <p className="wb-hint">{t("checkUpdated")}</p>}
        {!environmentReady && !needsPhone(program.definition, environment) &&
          <p className="wb-hint">{t("updateConditions")}</p>}
        {!!needsFix.length && <p className="wb-hint">{t("missingTarget")}</p>}
        <Failure error={validate.error} /><Failure error={execute.error} />
        {execute.error && <Link className="button" to="/runs">{t("checkRuns")}</Link>}
        {validate.data?.errors.map((err, i) => <p key={i} className="failure">{err}</p>)}
        {validate.data?.warnings.map((msg, i) => <p key={i} className="wb-hint">{msg}</p>)}
        {stale && !locked && <p role="status" className="wb-hint">{t("expiredReview")}</p>}
        {validate.data?.valid && !stale ? <>
          <span className="row"><CheckCircle size={18} />{t("validated")}</span>
          {receipt && <small>{t("expires")} · <time dateTime={new Date(receipt.expires_at).toISOString()}>
            {new Date(receipt.expires_at).toLocaleTimeString()}
          </time></small>}
          <label className="row"><input type="checkbox" checked={approved} disabled={locked} onChange={e => setApproved(e.target.checked)} />{t("confirm")}</label>
          <button className="primary" disabled={locked || !approved} onClick={() => execute.mutate()}><Play size={17} />{t("launchRun")}</button>
        </> : <button className="primary" disabled={locked || !ready} onClick={() => validate.mutate()}><ShieldCheck size={17} />{t("validate")}</button>}
        {after && execute.isPending && <p role="status">{t("afterWaiting")}</p>}
        {locked && <Loading />}
      </div>
    </aside>
  </div>;
}
