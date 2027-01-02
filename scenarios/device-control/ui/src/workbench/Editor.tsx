import { scheduleBrowser } from "./jobs";
import { pairPath, receiptPath, useReleaseRun } from "./releases";
import { restoredChecks } from "./journeyChecks";
import { environmentOf } from "./conditions";
import { selectors } from "@/consts/selectors";
import { create, fromJson, fromJsonString } from "@bufbuild/protobuf";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { ArrowLeft, Braces, CirclePlay, FileCode, Globe, History, Play, Save, SlidersHorizontal, Smartphone, Workflow } from "lucide-react";
import { Link, useBlocker, useLocation, useNavigate, useSearchParams } from "react-router-dom";
import { ChangeSource } from "@vrooli/proto-types/browser-automation-studio/v1/base/shared_pb";
import { WorkflowDefinitionV2Schema, WorkflowMetadataV2Schema, WorkflowSettingsV2Schema } from "@vrooli/proto-types/browser-automation-studio/v1/workflows/definition_pb";
import type { WorkflowSummary } from "@vrooli/proto-types/browser-automation-studio/v1/api/service_pb";
import { Failure, Loading, Sheet } from "@/components/Feedback";
import { i18n, useTranslation } from "@/i18n";
import { collectPages, getProgram, getSource, keys, projects, saveProgram, workflows, type BrowserProgram, type Program, type ProgramSummary } from "./api";
import { appendInput, browserProgram, deviceLabel, deviceProgram, incomplete, inputPattern, isSequence, parameters, sourceText } from "./model";
import { Steps } from "./Steps";
import { Numeric } from "./StepControls";
import Review, { Targets } from "./Review";
import { Badge } from "./common";

interface Session {
  program: Program;
  history: ProgramSummary[];
  source?: Awaited<ReturnType<typeof getSource>>;
  workflow?: WorkflowSummary;
}
const tabs = { flow: Workflow, details: SlidersHorizontal, inputs: Braces, test: CirclePlay, history: History } as const;
type Tab = keyof typeof tabs;

function asProgram(w: WorkflowSummary): BrowserProgram {
  if (!w.flowDefinition) throw new Error(i18n.t("workbench:invalidDoc"));
  return {
    id: w.id, name: w.name, version: w.version, device_id: "", recording_id: "", kind: "browser",
    step_count: w.flowDefinition.nodes.length, updated_at: w.updatedAt ? timestampDate(w.updatedAt).getTime() : 0, definition: w.flowDefinition,
  };
}

async function open(params: URLSearchParams, signal: AbortSignal): Promise<Session> {
  const id = params.get("program"), asset = params.get("asset"), workflowId = params.get("workflow");
  if (id) {
    const version = params.has("revision") ? Number(params.get("revision")) : undefined;
    if (version !== undefined && (!Number.isSafeInteger(version) || version <= 0)) throw new Error(i18n.t("workbench:invalidDoc"));
    return getProgram(id, version, signal);
  }
  if (asset) {
    const source = await getSource(asset, signal);
    const definition = fromJson(WorkflowDefinitionV2Schema, source.definition);
    return { source, history: [], program: { ...browserProgram(source.asset.name, []), definition, id: asset } };
  }
  if (workflowId) {
    const { workflow } = await workflows.getWorkflow({ workflowId }, { signal });
    if (!workflow) throw new Error(i18n.t("workbench:invalidDoc"));
    return { program: asProgram(workflow), workflow, history: [] };
  }
  const name = i18n.t("workbench:newProgram");
  return { program: params.get("new") === "device" ? deviceProgram(name) : browserProgram(name), history: [] };
}

function ProjectSave({ program, close }: { program: BrowserProgram; close: () => void }) {
  const { t } = useTranslation("workbench");
  const cache = useQueryClient();
  const navigate = useNavigate();
  const [projectId, choose] = useState("");
  const [name, setName] = useState("");
  const [folder, setFolder] = useState("");
  const list = useQuery({
    queryKey: ["workbench", "projects"], retry: false,
    queryFn: ({ signal }) => collectPages(async (offset, limit) =>
      (await projects.listProjects({ offset, limit }, { signal })).projects.flatMap(item => item.project ?? []), p => p.id),
  });
  const createProject = useMutation({
    mutationFn: () => projects.createProject({ name: name.trim(), folderPath: folder.trim() }),
    onSuccess: async response => { await list.refetch(); choose(response.project?.id ?? ""); },
  });
  const submit = useMutation({
    mutationFn: async () => {
      const { result } = await workflows.validateWorkflow({ workflow: program.definition });
      if (!result?.valid) throw new Error(result?.errors[0]?.message ?? t("invalidDoc"));
      const { workflow } = await workflows.createWorkflow({ projectId, name: program.name, flowDefinition: program.definition });
      if (!workflow?.id) throw new Error(t("invalidDoc"));
      return workflow.id;
    },
    onSuccess: id => { void cache.invalidateQueries({ queryKey: keys.workflows }); navigate("/library?workflow=" + id); },
  });
  return <Sheet title={t("saveToProject")} close={close}>
    <div className="stack">
      <p>{t("projectHint")}</p>
      {list.isLoading && <Loading />}<Failure error={list.error} retry={() => void list.refetch()} />
      <label className="field">{t("project")}<select value={projectId} onChange={e => choose(e.target.value)}>
        <option value="">—</option>
        {list.data?.map(p => <option value={p.id} key={p.id}>{p.name}</option>)}
      </select></label>
      <details className="wb-details">
        <summary>{t("createProject")}</summary>
        <div className="stack">
          <label className="field">{t("name")}<input value={name} onChange={e => setName(e.target.value)} /></label>
          <label className="field">{t("projectFolder")}<input value={folder} onChange={e => setFolder(e.target.value)} /></label>
          <button disabled={!name.trim() || !folder.trim() || createProject.isPending} onClick={() => createProject.mutate()}>{t("createProject")}</button>
          <Failure error={createProject.error} />
        </div>
      </details>
      <button className="primary" disabled={!projectId || submit.isPending} onClick={() => submit.mutate()}>{t("saveToProject")}</button>
      <Failure error={submit.error} />
    </div>
  </Sheet>;
}

function SourceEditor({ program, apply, close }: { program: BrowserProgram; apply: (p: Program) => void; close: () => void }) {
  const { t } = useTranslation("workbench");
  const [text, setText] = useState(() => sourceText(program));
  const [error, setError] = useState<unknown>();
  return <Sheet title={t("editSource")} close={close}>
    <form className="stack" onSubmit={e => {
      e.preventDefault();
      try {
        const definition = fromJsonString(WorkflowDefinitionV2Schema, text);
        const ids = definition.nodes.map(n => n.id);
        if (ids.includes("") || new Set(ids).size !== ids.length) throw new Error(t("invalidDoc"));
        apply({ ...program, definition }); close();
      } catch (err) { setError(err); }
    }}>
      <textarea aria-label={t("source")} dir="ltr" className="wb-code" spellCheck={false} rows={19} value={text} onChange={e => setText(e.target.value)} />
      <Failure error={error} /><button className="primary">{t("applyChanges")}</button>
    </form>
  </Sheet>;
}

function VersionHistory({ program, workflow, history, restore }: Session & { restore: (p: Program) => void }) {
  const { t, i18n } = useTranslation("workbench");
  const versions = useQuery({
    queryKey: ["workbench", "versions", workflow?.id, program.version], enabled: !!workflow, retry: false,
    queryFn: ({ signal }) => workflows.listWorkflowVersions({ workflowId: program.id }, { signal }),
  });
  const entries = workflow ? versions.data?.versions.map(v => ({
    version: v.version, updated_at: v.createdAt && timestampDate(v.createdAt), step_count: v.flowDefinition?.nodes.length,
  })) ?? [] : history;
  const load = useMutation({
    mutationFn: async (version: number) => {
      if (!workflow) return (await getProgram(program.id, version)).program;
      const previous = await workflows.getWorkflowVersion({ workflowId: program.id, version });
      if (!previous.flowDefinition) throw new Error(t("invalidDoc"));
      return asProgram({ ...workflow, flowDefinition: previous.flowDefinition });
    },
    onSuccess: p => restore({ ...p, version: program.version }),
  });
  return <section className="panel stack">
    <h2>{t("versionHistory")}</h2>
    <Failure error={versions.error ?? load.error} />
    {versions.isLoading && <Loading />}
    {!entries.length && !versions.isLoading && !versions.error && <p className="muted">{t("noHistory")}</p>}
    {entries.map(v => <div key={v.version} className="item row wrap">
      <div className="grow"><h3>{t("version", { value: v.version })}</h3>
        <small>{v.updated_at ? new Date(v.updated_at).toLocaleString(i18n.language) : ""} · {t((v.step_count ?? 0) === 1 ? "stepSingle" : "stepCount", { value: v.step_count ?? 0 })}</small>
      </div>
      {v.version !== program.version && <button disabled={load.isPending} onClick={() => load.mutate(v.version)}>{t("restore")}</button>}
    </div>)}
  </section>;
}

function Workspace({ entry, back }: { entry: Session; back: string }) {
  const { t } = useTranslation("workbench");
  const cache = useQueryClient(), navigate = useNavigate();
  const [params] = useSearchParams();
  const previousState:unknown = useLocation().state;
  const paired=useReleaseRun(params.get("paired")??undefined);
  const original=paired.data?.check[entry.program.kind];
  const repair=!entry.workflow&&!entry.source&&!paired.error&&paired.data?.finished_at&&
    original?.id===entry.program.id&&original.version===entry.program.version?paired.data:undefined;
  const [validation, changeValidation] = useState(() => entry.program.kind==="browser" ? restoredChecks(previousState):undefined);
  const [environment, changeEnvironment] = useState(() =>
    entry.program.kind==="browser" && previousState && typeof previousState==="object" && "environment" in previousState
      ? environmentOf(previousState.environment) : undefined);
  const [baseline, setBaseline] = useState(entry);
  const [program, set] = useState(entry.program);
  const [tab, show] = useState<Tab>(params.get("tab") === "test" ? "test" : "flow");
  const [position, select] = useState(() => {
    const steps = entry.program.kind === "browser" ? entry.program.definition.nodes : entry.program.definition.steps;
    return Math.max(0, steps.findIndex(step => step.id === params.get("step")));
  });
  const [modal, showModal] = useState<"source" | "project">();
  const [previous, setPrevious] = useState<Program>();
  const [inputName, nameInput] = useState("");
  const allowNavigation = useRef(false);
  const { source, workflow } = baseline;
  const count = program.kind === "browser" ? program.definition.nodes.length : program.definition.steps.length;
  const index = Math.max(0, Math.min(position, count - 1));
  const dirty = !source && (program !== baseline.program || !program.version);
  const changed = program !== baseline.program;
  const blocker = useBlocker(() => changed && !allowNavigation.current);
  useEffect(() => {
    if (!changed) return;
    const warn = (e: BeforeUnloadEvent) => { e.preventDefault(); };
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [changed]);

  function edit(p: Program) {
    setPrevious(program); set(p);
  }
  const save = useMutation({
    mutationFn: async (copy: boolean) => {
      if (copy) return saveProgram({ ...program, id: crypto.randomUUID(), version: 0 });
      if (!workflow || program.kind !== "browser") return saveProgram(program);
      const response = await workflows.updateWorkflow({
        name: program.name, workflowId: program.id, expectedVersion: program.version,
        folderPath: workflow.folderPath, description: program.definition.metadata?.description ?? workflow.description, tags: workflow.tags,
        source: ChangeSource.MANUAL, flowDefinition: program.definition,
      });
      if (!response.workflow) throw new Error(t("invalidDoc"));
      return asProgram({ ...response.workflow, flowDefinition: response.flowDefinition ?? response.workflow.flowDefinition });
    },
    onSuccess: (saved, copy) => {
      void cache.invalidateQueries({ queryKey: workflow && !copy ? keys.workflows : keys.library });
      if(repair){
        allowNavigation.current=true;
        navigate(pairPath(saved,repair),{replace:true});
        return;
      }
      if (params.has("new") || copy) {
        allowNavigation.current = true;
        const next = new URLSearchParams(back.split("?")[1]);
        next.set("program", saved.id);
        if (tab === "test") next.set("tab", "test");
        navigate("/library?" + next.toString(), { replace: true, state:{ environment,validation } });
        return;
      }
      if (params.has("revision")) {
        allowNavigation.current = true;
        const next = new URLSearchParams(params);
        next.delete("revision");
        if (tab === "test") next.set("tab","test");
        navigate("/library?"+next.toString(), {replace:true,state:{ environment,validation }});
        return;
      }
      set(saved); setPrevious(undefined);
      setBaseline({ ...baseline, program: saved, history: [saved, ...baseline.history] });
      void cache.invalidateQueries({ queryKey: ["workbench", "editor"] });
    },
  });
  const locked = !!source || save.isPending;
  const blocked = !count || incomplete(program).length > 0;
  const names = parameters(program);
  const historical = !workflow && !source && (baseline.history[0]?.version ?? 0) > program.version;
  const saveLabel = historical ? "copy" : workflow ? "saveVersion" : "saveDraft";
  const shouldSave = dirty && !!program.name.trim() && !locked;
  return <>
    <div className="row wb-breadcrumb">
      <Link className="button ghost" to={repair?receiptPath(repair.id):back}><ArrowLeft size={16} className="back-arrow" />{t(repair?"originalReport":"library")}</Link>
      <span>›</span><small>{source?.asset.scenario ?? t(workflow ? "projectWorkflows" : "programs")}</small>
      <span>›</span><Badge status={source ? t("readonly") : dirty ? t("unsaved") : t("version", { value: program.version })} />
    </div>
    <div className="row wrap wb-editor-title">
      <h1 className="grow">{program.name || t("newProgram")}</h1>
      <div className="row wrap">
        {!source && <button disabled={!shouldSave} onClick={() => save.mutate(historical)}><Save size={16} />{t(saveLabel)}</button>}
        <button data-testid={selectors.pages.reviewTest} className="primary" onClick={() => show("test")}><Play size={16} />{t(source ? "reviewTest" : "testProgram")}</button>
      </div>
    </div>
    {historical && <div className="row wrap wb-hint">
      <p className="grow">{t("reviewHistory",{value:program.version})}</p>
      <Link className="button" to={"/library?program="+program.id}>{t("openCurrent")}</Link>
    </div>}
    {repair&&<p className="muted">{t("releaseRepairHint",{name:repair.check.name})}</p>}
    <div className="row wb-tabs">
      <div className="strip grow">
        {(Object.keys(tabs) as Tab[]).map(k => {
          if (source && k === "history") return null;
          const Icon = tabs[k];
          return <button key={k} className="ghost" aria-pressed={tab === k} onClick={() => show(k)}><Icon size={17} />{t(k)}</button>;
        })}
      </div>
      {tab !== "test" && <small className="wb-desktop row">{program.kind === "browser" ? <Globe size={16} /> : <Smartphone size={16} />}{deviceLabel(program.device_id) || t(program.kind)}</small>}
    </div>
    {save.error && <div className="wb-error"><Failure error={save.error} /><button onClick={() => save.mutate(true)}>{t("copy")}</button></div>}
    {workflow && changed && <p className="wb-hint">{t("projectGuard")}</p>}
    {tab === "flow" && <Steps program={program} edit={edit} locked={locked} index={index} select={select}
      undo={!locked && previous ? () => { set(previous); setPrevious(undefined); } : undefined} />}
    {tab === "details" && <div className="wb-split">
      <section className="panel stack">
        <h2>{t("details")}</h2>
        {source && <>
          <p>{source.description}</p><small>{t("sourceHint", { scenario: source.asset.scenario })}</small>
          <code>{source.asset.path}</code><small>{source.digest}</small>
          {source.asset.requirements?.map(r => <code key={r}>{r}</code>)}
          {source.asset.kind === "case" && !source.asset.invalid && <Link className="button" to={"/library?suite=new&case="+source.asset.id}>{t("suiteFromCase")}</Link>}
        </>}
        <label className="field">{t("name")}<input disabled={locked} value={program.name} onChange={e => edit({ ...program, name: e.target.value })} /></label>
        {program.kind === "device" ? <fieldset disabled={locked}><Targets value={program.device_id} change={device_id => edit({ ...program, device_id })} /></fieldset> :
          <fieldset className="stack" disabled={locked}>
            {!source && <label className="field">{t("description")}
              <textarea rows={3} value={program.definition.metadata?.description ?? workflow?.description ?? ""}
                onChange={e => edit({ ...program, definition: { ...program.definition,
                  metadata: { ...(program.definition.metadata ?? create(WorkflowMetadataV2Schema)), description:e.target.value } } })} />
            </label>}
            <div className="wb-fields">
              {(["viewportWidth", "viewportHeight"] as const).map(k => <Numeric key={k}
                label={t(k === "viewportWidth" ? "width" : "height")} min={1} max={8192} value={program.definition.settings?.[k]}
                change={value => edit({ ...program, definition: { ...program.definition,
                  settings: create(WorkflowSettingsV2Schema, { ...program.definition.settings, [k]: value }) } })} />)}
            </div>
          </fieldset>}
        {program.recording_id && <small>{t("recordingId")} · {program.recording_id}</small>}
        <details className="wb-details"><summary>{t("source")}</summary>
          <pre className="wb-code" dir="ltr">{sourceText(program)}</pre>
        </details>
        {program.kind === "browser" && !locked && <button onClick={() => showModal("source")}><FileCode size={17} />{t("editSource")}</button>}
      </section>
      <div className="stack">
        <div className="wb-hero stack"><span className="eyebrow">{t(program.kind)}</span><h2>{t((count) === 1 ? "stepSingle" : "stepCount", { value: count })}</h2>
          {source ? <p>{t(source.asset.eligible ? "ownerValidation" : "scenarioGuard")}</p> :
            <button onClick={() => save.mutate(true)} disabled={locked || !program.name.trim()}>{t("copy")}</button>}
        </div>
        {program.kind === "browser" && !source && !workflow && <section className="panel stack">
          <p className="muted">{t("projectHint")}</p>
          <button disabled={dirty || blocked} onClick={() => showModal("project")}>{t("saveToProject")}</button>
          {dirty && <small>{t("saveFirst")}</small>}
        </section>}
        {!workflow && !source && program.id && !dirty && !locked && <Link className="button" to={pairPath(program)}>{t("pairProgram")}</Link>}
        {program.kind === "device" && program.id && !dirty && !locked && <Link className="button" to={"/schedules?new=1&type=device&asset=" + program.id + "&version=" + String(program.version)}>{t("scheduleReview")}</Link>}
        {program.kind==="browser" && program.id && !source && !dirty && !locked && <Link className="button"
          to={scheduleBrowser(workflow?.id ?? program.id, program.version, !!workflow)}>{t("schedule")}</Link>}
      </div>
    </div>}
    {tab === "inputs" && <section className="panel stack">
      <h2>{t("inputs")}</h2>
      <p className="muted">{t("editorInputHint", { example: "{{destination}}" })}</p>
      {names.length ? names.map(name => <code key={name}>{"{{" + name + "}}"}</code>) : <strong>{t("noInputs")}</strong>}
      {!locked && (program.kind === "device" || isSequence(program.definition)) && <form className="stack" onSubmit={event => {
        event.preventDefault();
        if (!inputPattern.test(inputName)) return;
        edit(appendInput(program, inputName));
        nameInput(""); select(count); show("flow");
      }}>
        <label className="field">{t("inputName")}
          <input autoComplete="off" dir="ltr" maxLength={64} value={inputName} onChange={e => nameInput(e.target.value)} />
        </label>
        <small>{t("inputFormat")}</small>
        {program.kind === "browser" && <small>{t("inputDestination")}</small>}
        <button className="primary" disabled={!inputPattern.test(inputName)}>{t("inputStep")}</button>
      </form>}
    </section>}
    {tab === "test" && (dirty ? <section className="panel blank">
      <h2>{t("saveFirst")}</h2>
      <button className="primary" disabled={!shouldSave} onClick={() => save.mutate(historical)}><Save size={16} />{t(saveLabel)}</button>
    </section> : <Review validation={validation} changeValidation={changeValidation} environment={environment} changeEnvironment={changeEnvironment} program={program} source={source} workflow={workflow} inspect={i => { select(i); show("flow"); }} />)}
    {tab === "history" && <VersionHistory {...baseline} restore={p => { edit(p); select(0); show("flow"); }} />}
    {modal === "project" && program.kind === "browser" && <ProjectSave program={program} close={() => showModal(undefined)} />}
    {modal === "source" && program.kind === "browser" && <SourceEditor program={program} close={() => showModal(undefined)} apply={edit} />}
    {blocker.state === "blocked" && <Sheet title={t("unsaved")} close={() => blocker.reset()}>
      <div className="stack"><p>{t("leaveWarning")}</p><button className="primary" onClick={() => blocker.reset()}>{t("keepEditing")}</button>
        <button className="danger" onClick={() => blocker.proceed()}>{t("discard")}</button></div>
    </Sheet>}
  </>;
}

export default function Editor() {
  const { t } = useTranslation("workbench");
  const [params] = useSearchParams();
  const back = new URLSearchParams(params);
  for (const k of ["workflow", "asset", "new", "program", "tab", "step", "revision", "paired"]) back.delete(k);
  const path = "/library" + (back.toString() ? "?" + back.toString() : "");
  const entry = useQuery({
    queryKey: ["workbench", "editor", params.toString()], retry: false, gcTime: 0, refetchOnWindowFocus: false,
    queryFn: ({ signal }) => open(params, signal),
  });
  if (entry.error) return <div className="stack"><Link className="button ghost" to={path}>{t("back")}</Link>
    <Failure error={entry.error} retry={() => void entry.refetch()} /></div>;
  return entry.data ? <Workspace key={params.toString()} entry={entry.data} back={path} /> : <Loading />;
}
