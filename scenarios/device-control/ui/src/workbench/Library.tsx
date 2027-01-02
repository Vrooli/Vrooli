import { useListFilters } from "./useListFilters";
import { useEffect, useMemo, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "react-router-dom";
import { ArrowRight, Clapperboard, Ellipsis, FileCode, Folder, FolderOpen, Globe, Layers, MonitorSmartphone, Library as LibraryIcon, Plus, RefreshCw, Smartphone, Star, Upload, Workflow, ListChecks } from "lucide-react";
import { useTranslation } from "@/i18n";
import { Failure, Loading, Sheet } from "@/components/Feedback";
import { getCatalog, keys, setBookmark, useCatalog, useLibrary, useWorkflows, type Bookmark } from "./api";
import { receiveChromeDraft } from "../../../extension-client/bridge";
import { importRecording } from "./recording";
import { deviceLabel } from "./model";
import { Badge, Pages } from "./common";
import { DeviceCapabilities } from "./DeviceCapabilities";

interface Item {
  ref: string;
  name: string;
  target: [key: string, id: string];
  type: "program" | "recording" | "workflow" | "test" | "flow" | "action" | "suite" | "release";
  scope: "drafts" | "projectWorkflows" | "scenarioTests" | "suites" | "releaseChecks";
  scenario?: string;
  path: string;
  device?: string;
  count: number;
  status: string;
}
const icons = { release: MonitorSmartphone, suite: ListChecks, program: Workflow, recording: Clapperboard, workflow: Layers, test: FileCode, flow: Workflow, action: FileCode };
const perPage = 30;
const collator = new Intl.Collator(undefined, { numeric: true });
const cmp = (a: string, b: string) => collator.compare(a, b);

function NewItem({ close }: { close: () => void }) {
  const { t } = useTranslation("workbench");
  const navigate = useNavigate();
  const load = useMutation({ mutationFn: importRecording, onSuccess: path => navigate(path) });
  const [canReceive, setCanReceive] = useState(false);
  const { mutate, isPending } = load;
  useEffect(() => {
    if (isPending) return;
    return receiveChromeDraft(setCanReceive, draft => mutate({ draft }));
  }, [isPending, mutate]);
  return <Sheet title={t("createOrImport")} close={close}>
    <div className="stack">
      <Link className="button menurow" to="/library?new=browser"><Globe /><span className="grow"><strong>{t("browserProgram")}</strong><small>{t("browserIntro")}</small></span></Link>
      <Link className="button menurow" to="/library?new=device"><Smartphone /><span className="grow"><strong>{t("deviceProgram")}</strong><small>{t("deviceIntro")}</small></span></Link>
      <Link className="button menurow" to="/library?release=new"><MonitorSmartphone /><span className="grow"><strong>{t("release")}</strong><small>{t("releaseIntro")}</small></span></Link>
      <Link className="button menurow" to="/devices"><Clapperboard /><span className="grow"><strong>{t("startFromRecording")}</strong><small>{t("recordIntro")}</small></span></Link>
      <Link className="button menurow" to="/library?suite=new"><ListChecks /><span className="grow"><strong>{t("suite")}</strong><small>{t("suiteIntro")}</small></span></Link>
      <label className="field">
        <span className="row"><Upload size={17} />{t("importRecording")}</span>
        <small>{t(canReceive && !isPending ? "importFromChrome" : "importIntro")}</small>
        <input type="file" accept=".json,application/json" disabled={load.isPending} onChange={e => {
          const file = e.target.files?.[0];
          if (file) load.mutate(file);
          e.target.value = "";
        }} />
      </label>
      {load.isPending && <Loading />}<Failure error={load.error} />
    </div>
  </Sheet>;
}

export default function Library() {
  const { t } = useTranslation("workbench");
  const { params, update: choose, clear } = useListFilters();
  const queryClient = useQueryClient();
  const library = useLibrary();
  const catalog = useCatalog();
  const project = useWorkflows();
  const inspect = catalog.data?.assets.find(a => a.id === params.get("inspect"));
  const [adding, setAdding] = useState(false);
  const [selected, setSelected] = useState<Item>();
  const [folder, setFolder] = useState("");
  const [choosing, setChoosing] = useState(false);
  const [expand, setExpand] = useState(false);
  const q = params.get("q") ?? "";
  const type = params.get("kind") ?? "";
  const scope = params.get("scope") ?? "";
  const detail = ([key, id]: Item["target"]) => {
    const next = new URLSearchParams(params);
    next.set(key, id);
    return "/library?" + next.toString();
  };
  const refresh = useMutation({
    mutationFn: () => getCatalog(true),
    onSuccess: value => queryClient.setQueryData(keys.catalog, value),
  });
  const organize = useMutation({
    mutationFn: setBookmark,
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: keys.library });
      setSelected(undefined);
    },
  });

  // Index once per owner response. Keystrokes only filter the index, and
  // we build URLs just for the visible page to preserve its search state.
  const items = useMemo(() => {
    const indexed: Item[] = [];
    for (const p of library.data?.programs ?? []) {
      indexed.push({ ref: "draft:" + p.id, name: p.name, target: ["program", p.id],
        type: p.recording_id ? "recording" : "program", scope: "drafts", device:p.device_id, path: deviceLabel(p.device_id) || t(p.kind), count: p.step_count, status: "draft" });
    }
    for (const check of library.data?.releases ?? []) {
      indexed.push({ref:"release:"+check.id,name:check.name,target:["release",check.id],type:"release",scope:"releaseChecks",
        path:t(check.device_first?"deviceToBrowser":"browserToDevice"),count:2,status:t("version",{value:check.version})});
    }
    for (const suite of library.data?.suites ?? []) {
      indexed.push({ ref: "suite:" + suite.id, name: suite.name, target: ["suite", suite.id], type: "suite",
        scope: "suites", path: suite.scenario, scenario: suite.scenario, count: suite.case_ids.length,
        status: t("version", { value: suite.version }) });
    }
    for (const w of project.data ?? []) {
      indexed.push({ ref: "project:" + w.id, name: w.name, target: ["workflow", w.id],
        type: "workflow", scope: "projectWorkflows", path: w.folderPath || t("browser"), count: w.flowDefinition?.nodes.length ?? 0,
        status: t("version", { value: w.version }) });
    }
    for (const a of catalog.data?.assets ?? []) {
      indexed.push({ ref: "scenario:" + a.id, name: a.name, target: [a.invalid ? "inspect" : "asset", a.id], type: a.kind === "flow" || a.kind === "action" ? a.kind : "test",
        scope: "scenarioTests", scenario: a.scenario, path: [a.scenario, a.path, ...(a.requirements ?? [])].join(" "), count: a.step_count,
        status: a.invalid ? "needsReview" : a.eligible ? "observer" : "linked" });
    }
    return indexed;
  }, [library.data, project.data, catalog.data, t]);
  const bookmarks = useMemo(() => new Map((library.data?.bookmarks ?? []).map(b => [b.ref, b])), [library.data]);
  const bookmark = (item: Item): Bookmark => bookmarks.get(item.ref) ?? { ref: item.ref, folder: "", starred: false };
  const folders = useMemo(() => [...new Set([...bookmarks.values()].flatMap(b => !b.folder ? [] :
    b.folder.split("/").map((_, i, parts) => parts.slice(0, i + 1).join("/"))))].sort(cmp), [bookmarks]);
  const scenarios = useMemo(() => [...new Set((catalog.data?.assets ?? []).map(a => a.scenario))].sort(cmp), [catalog.data]);
  const filter = q.trim().toLocaleLowerCase();
  const matched = items.filter(item => {
    const b = bookmark(item);
    const inScope = !scope || scope === item.scope || (scope === "starred" && b.starred) ||
      (scope.startsWith("scenario:") && item.scenario === scope.slice(9)) ||
      (scope.startsWith("folder:") && (b.folder === scope.slice(7) || b.folder.startsWith(scope.slice(7) + "/")));
    return inScope && (!type || item.type === type) && (!filter || [item.name, item.path, item.device, b.folder].join(" ").toLocaleLowerCase().includes(filter));
  });
  const offset = Math.max(0, Math.min((Math.ceil(matched.length / perPage) - 1) * perPage, Math.trunc(Number(params.get("offset"))) || 0));
  const shown = matched.slice(offset, offset + perPage);
  const latest = items.find(item => !item.scenario && item.type!=="release");
  const title = ["starred", "drafts", "projectWorkflows", "scenarioTests", "suites", "releaseChecks"].find(k => k === scope);
  const titleText = title === "starred" || title === "drafts" || title === "projectWorkflows" || title === "scenarioTests" || title === "suites" || title === "releaseChecks" ? t(title)
    : scope.includes(":") ? scope.slice(scope.indexOf(":") + 1) : t("allItems");
  function nav(value: string, text: string, Icon = Folder) {
    return <button key={value} className="ghost" aria-pressed={scope === value} onClick={() => { choose("scope", value); setChoosing(false); }}>
      <Icon size={17} />{text}
    </button>;
  }
  const foldersNav = <div className="wb-folders">
    {nav("", t("allItems"), LibraryIcon)}
    {nav("starred", t("starred"), Star)}
    <div className="eyebrow">{t("folders")}</div>
    {nav("drafts", t("drafts"))}
    {nav("releaseChecks", t("releaseChecks"), MonitorSmartphone)}
    {nav("projectWorkflows", t("projectWorkflows"))}
    {nav("scenarioTests", t("scenarioTests"))}
    {nav("suites", t("suites"), ListChecks)}
    {!!scenarios.length && <details open={expand || scope.startsWith("scenario:")} onToggle={e => setExpand(e.currentTarget.open)}>
      <summary>{t("scenarios")} · {scenarios.length}</summary>
      <div className="wb-subfolders">{(expand || scope.startsWith("scenario:")) && scenarios.map(s => nav("scenario:" + s, s))}</div>
    </details>}
    {folders.map(f => nav("folder:" + f, f))}
    <div className="eyebrow">{t("tools")}</div>
    <button className="ghost" onClick={() => { setChoosing(false); setAdding(true); }}><Workflow size={17} />{t("editor")}</button>
    <button className="ghost" onClick={() => refresh.mutate()} disabled={refresh.isPending}><RefreshCw size={17} className={refresh.isPending ? "spin" : ""} />{t("refreshIndex")}</button>
  </div>;

  const busy = library.isLoading || catalog.isLoading || project.isLoading;
  return <>
    <div className="row headline">
      <div className="grow"><h1>{t("library")}</h1><p>{t("libraryIntro")}</p></div>
      <Link className="button wb-desktop" to="/library?release=new"><MonitorSmartphone size={17}/>{t("newRelease")}</Link>
      <button className="primary" onClick={() => setAdding(true)}><Plus size={16} />{t("new")}</button>
    </div>
    <div className="wb-library">
      <aside className="wb-desktop">{foldersNav}</aside>
      <div className="stack">
        {!scope && !q && !type && <DeviceCapabilities />}
        {!scope && !q && !type && <section className="wb-hero stack">
          <span className="eyebrow">{latest?.scope === "drafts" ? t("latestDraft") : latest ? t("latestWorkflow") : t("editor")}</span>
          <h2>{latest?.name ?? t("startFromRecording")}</h2>
          <p>{latest ? [latest.path, latest.count === 1 ? t("stepSingle") : t("stepCount", { value: latest.count })].join(" · ") : t("recordIntro")}</p>
          <Link className="button" to={latest ? detail(latest.target) : "/devices"}><ArrowRight size={17} />{latest ? t("continueEditing") : t("openDevices")}</Link>
        </section>}
        <div className="wb-filters">
          <strong className="wb-desktop">{titleText}</strong>
          <button className="wb-mobile" onClick={() => setChoosing(true)}><FolderOpen size={17} />{titleText}</button>
          <input type="search" aria-label={t("search")} placeholder={t("search")} value={q} onChange={e => choose("q", e.target.value)} />
          <select aria-label={t("allTypes")} value={type} onChange={e => choose("kind", e.target.value)}>
            <option value="">{t("allTypes")}</option>
            {(["program", "recording", "workflow", "test", "flow", "action", "suite", "release"] as const).map(k => <option key={k} value={k}>{t(k)}</option>)}
          </select>
        </div>
        {busy && <Loading />}
        <Failure error={library.error ?? (!selected ? organize.error : null)} heading={t("drafts")} retry={() => void library.refetch()} />
        <Failure error={catalog.error ?? refresh.error} heading={t("scenarioTests")} retry={() => refresh.mutate()} />
        <Failure error={project.error} heading={t("projectWorkflows")} retry={() => void project.refetch()} />
        {catalog.data?.unavailable.length ? <p className="muted">{t("excluded", { names: catalog.data.unavailable.join(", ") })}</p> : null}
        {!busy && !shown.length ? <div className="panel blank">
          <FolderOpen size={30} /><h2>{items.length ? t("noMatches") : t("emptyLibrary")}</h2>
          <button onClick={() => items.length ? clear() : setAdding(true)}>{items.length ? t("clear") : t("newProgram")}</button>
        </div> : null}
        {!!shown.length && <div className="panel wb-list">
          {shown.map(item => {
            const b = bookmark(item), Icon = icons[item.type];
            return <div key={item.ref} className="wb-entry">
              <Link to={detail(item.target)} className="row grow">
                <span className="wb-glyph"><Icon size={19} /></span>
                <span className="grow"><strong>{item.name}</strong><small>{[t(item.type), item.type==="release" ? item.path : t(item.type === "suite" ? item.count === 1 ? "caseSingle" : "caseCount" : item.count === 1 ? "stepSingle" : "stepCount", { value: item.count }), item.scenario ?? ""].filter(Boolean).join(" · ")}</small></span>
                <Badge status={item.status} />
                <small className="wb-location">{b.folder || item.scenario || (item.type==="release" ? "" : item.path)}</small>
              </Link>
              <button className="ghost icon" disabled={!library.data || organize.isPending} aria-label={t(b.starred ? "removeStar" : "addStar", { name: item.name })}
                onClick={() => organize.mutate({ ...b, starred: !b.starred })}><Star size={17} fill={b.starred ? "currentColor" : "none"} /></button>
              <button className="ghost icon" aria-label={t("organize") + " · " + item.name} disabled={!library.data} onClick={() => {
                organize.reset(); setFolder(b.folder); setSelected(item);
              }}><Ellipsis size={18} /></button>
            </div>;
          })}
        </div>}
        <Pages first={offset} shown={shown.length} total={matched.length} update={delta => {
          choose("offset", String(offset + delta * perPage)); window.scrollTo(0, 0);
        }} />
      </div>
    </div>
    {inspect && <Sheet title={t("reviewSource")} close={() => choose("inspect", "")}>
      <div className="stack">
        <h3>{inspect.name}</h3>
        <small>{inspect.scenario}</small><code dir="ltr">{inspect.path}</code>
        <p>{t(inspect.kind === "registry_only" ? "missingSource" : "invalidSource")}</p>
        {inspect.requirements?.map(id => <code key={id}>{id}</code>)}
        <button className="primary" disabled={refresh.isPending} onClick={() => refresh.mutate(undefined,{
          onSuccess: () => choose("inspect",""),
        })}><RefreshCw size={16}/>{t("refreshIndex")}</button>
        <Failure error={refresh.error}/>
      </div>
    </Sheet>}
    {adding && <NewItem close={() => setAdding(false)} />}
    {choosing && <Sheet title={t("selectFolder")} close={() => setChoosing(false)}>{foldersNav}</Sheet>}
    {selected && <Sheet title={selected.name} close={() => setSelected(undefined)}>
      <form className="stack" onSubmit={e => { e.preventDefault(); organize.mutate({ ...bookmark(selected), folder }); }}>
        <label className="field">{t("folder")}<input list="wb-folder-values" value={folder} onChange={e => setFolder(e.target.value)} placeholder={t("folderExample")} /></label>
        <datalist id="wb-folder-values">{folders.map(f => <option key={f} value={f} />)}</datalist>
        <small>{t("folderHint")}</small>
        <Failure error={organize.error} />
        <button className="primary" disabled={organize.isPending}>{t("save")}</button>
      </form>
    </Sheet>}
  </>;
}
