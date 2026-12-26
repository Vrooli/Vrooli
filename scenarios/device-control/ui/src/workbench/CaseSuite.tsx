import { useRef, useState } from "react";
import { Link, useBlocker, useNavigate, useSearchParams } from "react-router-dom";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, Check, Copy, ListChecks, Save, Star } from "lucide-react";
import { useTranslation } from "@/i18n";
import { Failure, Loading, Sheet } from "@/components/Feedback";
import { getCatalog, keys, prepareHandoff, saveSuite, useCatalog, useLibrary, type Asset, type Suite } from "./api";
import { Badge, Pages } from "./common";

const size = 20;
const waitTemplate = "workflow-health validate wait <run-id>";
function Selection({ initial, assets, stars, back }: {
  initial: Suite; assets: Asset[]; stars: Set<string>; back: string;
}) {
  const { t } = useTranslation("workbench");
  const cache = useQueryClient(), navigate = useNavigate();
  const [saved, setSaved] = useState(initial);
  const [item, set] = useState(initial);
  const [filter, filterBy] = useState<"all" | "starred" | "selectedCases">("all");
  const [query, search] = useState("");
  const [offset, page] = useState(0);
  const leave = useRef(false);
  const dirty = item !== saved;
  const blocker = useBlocker(() => dirty && !leave.current);
  const cases = assets.filter(a => a.kind === "case" && !a.invalid && a.step_count > 0);
  const scenarios = [...new Set(cases.map(a => a.scenario))].sort();
  const choices = cases.filter(a => a.scenario === item.scenario);
  const available = new Map(choices.map(a => [a.id, a]));
  const selected = new Set(item.case_ids);
  const valid = item.case_ids.filter(id => available.has(id));
  const missing = valid.length !== selected.size;
  const needsReview = valid.some(id => !available.get(id)?.eligible);
  const text = query.trim().toLocaleLowerCase();
  const matching = choices.filter(a =>
    (filter === "all" || (filter === "starred" ? stars.has(a.id) : selected.has(a.id))) &&
    (!text || [a.name, a.path, ...(a.requirements ?? [])].join(" ").toLocaleLowerCase().includes(text)));
  const first = Math.max(0, Math.min(offset, (Math.ceil(matching.length / size) - 1) * size));
  const shown = matching.slice(first, first + size);
  const ready = !!item.scenario && !!item.name.trim() && !!selected.size && !missing && selected.size <= 500;
  const refresh = useMutation({
    mutationFn: () => getCatalog(true),
    onSuccess: index => cache.setQueryData(keys.catalog, index),
  });
  const save = useMutation({
    mutationFn: () => saveSuite(item),
    onSuccess: async value => {
      setSaved(value); set(value);
      await cache.invalidateQueries({ queryKey: keys.library });
      if (!initial.id) {
        leave.current = true;
        const route = new URL(back, location.href);
        route.searchParams.set("suite", value.id);
        navigate(route.pathname + route.search,{replace:true});
      }
    },
  });
  const prepare = useMutation({mutationFn: () => prepareHandoff(saved)});
  const copy = useMutation({mutationFn: (command: string) => navigator.clipboard.writeText(command)});
  const pending = save.isPending || prepare.isPending;
  function update(patch: Partial<Suite>) {
    save.reset(); prepare.reset(); copy.reset();
    set({ ...item, ...patch });
  }
  return <>
    <div className="row headline">
      <div className="grow"><h1>{t("suite")}</h1><p>{t("suiteIntro")}</p></div>
      <Link className="button ghost" to={back}><ArrowLeft size={15} className="back-arrow"/>{t("library")}</Link>
    </div>
    <div className="wb-split">
      <div className="stack">
        <fieldset disabled={pending} className="panel stack">
          <label className="field">{t("suiteName")}
            <input maxLength={240} value={item.name} onChange={e => update({name:e.target.value})} />
          </label>
          <label className="field">{t("scenarioName")}
            <select disabled={!!selected.size} value={item.scenario} onChange={e => {
              update({scenario:e.target.value}); page(0); search(""); filterBy("all");
            }}>
              <option value="">{t("chooseScenario")}</option>
              {!!item.scenario && !scenarios.includes(item.scenario) && <option>{item.scenario}</option>}
              {scenarios.map(name => <option key={name}>{name}</option>)}
            </select>
          </label>
        </fieldset>
        {item.scenario && <>
          <div className="segments">{(["all","starred","selectedCases"] as const).map(value =>
            <button key={value} className="ghost" aria-pressed={filter === value} onClick={() => { filterBy(value); page(0); }}>
              {t(value)}
            </button>)}</div>
          <input type="search" placeholder={t("findCases")} aria-label={t("findCases")} value={query}
            onChange={e => { search(e.target.value); page(0); }} />
          {shown.length ? <div className="panel wb-list">
            {shown.map(a => <label key={a.id} className="wb-entry wb-case row">
              <input type="checkbox" checked={selected.has(a.id)} disabled={pending}
                onChange={e => update({case_ids: e.target.checked ? [...item.case_ids, a.id] : item.case_ids.filter(id => id !== a.id)})} />
              <span className="grow"><strong>{a.name}</strong><small dir="ltr">{a.path}</small></span>
              {stars.has(a.id) && <Star size={15} aria-label={t("starred")} fill="currentColor" />}
              <Badge status={a.eligible ? "observer" : "linked"} />
            </label>)}
          </div> : <p className="muted">{t("noMatches")}</p>}
          <Pages first={first} shown={shown.length} total={matching.length} update={delta => page(first + delta * size)} />
        </>}
      </div>
      <aside className="stack wb-side">
        <section className="stack wb-hero">
          <span className="eyebrow">{t("selectedCases")}</span>
          <h2>{t(selected.size === 1 ? "caseSingle" : "caseCount",{value:selected.size})}</h2>
          <p>{dirty ? t("unsaved") : item.version ? t("version",{value:item.version}) : t("draft")}</p>
          {!!selected.size && <button disabled={pending} onClick={() => { update({case_ids:[]}); filterBy("all"); }}>{t("clearCases")}</button>}
        </section>
        {missing && <div className="panel stack">
          <p>{t("casesMissing")}</p>
          <button disabled={refresh.isPending} onClick={() => refresh.mutate()}>{t("refreshIndex")}</button>
          <button disabled={pending} onClick={() => update({case_ids:valid})}>{t("pruneCases")}</button>
          <Failure error={refresh.error} />
        </div>}
        {selected.size > 500 && <p className="wb-hint">{t("selectionLimit")}</p>}
        {needsReview && <p className="wb-hint">{t("requiresReview")}</p>}
        <Failure error={save.error ?? prepare.error} />
        <button className="primary" disabled={!dirty || !ready || pending} onClick={() => save.mutate()}><Save size={17}/>{t("saveSuite")}</button>
        {!dirty && ready && item.id && (needsReview || selected.size > 8 ? <small>{t("suiteRules")}</small> :
          <Link className="button" to={"/schedules?new=1&type=suite&asset=" + item.id + "&version=" + String(item.version)}>{t("scheduleReview")}</Link>)}
        <button disabled={dirty || !ready || pending || !item.id} onClick={() => prepare.mutate()}><ListChecks size={17}/>{t("prepareHandoff")}</button>
      </aside>
    </div>
    {prepare.data && <Sheet title={t("prepareHandoff")} close={() => { prepare.reset(); copy.reset(); }}>
      <div className="stack">
        <p>{t("handoffReview")}</p>
        <pre dir="ltr" className="wb-code">{prepare.data.command}</pre>
        <button className="primary" disabled={copy.isPending} onClick={() => copy.mutate(prepare.data.command)}>
          {copy.isSuccess ? <Check size={17}/> : <Copy size={17}/>}{t(copy.isSuccess ? "commandCopied" : "copyCommand")}
        </button>
        <Failure error={copy.error} />
        <p>{t("handoffWait")}</p>
        <pre dir="ltr" className="wb-code">{waitTemplate}</pre>
      </div>
    </Sheet>}
    {blocker.state === "blocked" && <Sheet title={t("unsaved")} close={() => blocker.reset()}>
      <div className="stack"><p>{t("leaveWarning")}</p><button className="primary" onClick={() => blocker.reset()}>{t("keepEditing")}</button>
        <button className="danger" onClick={() => blocker.proceed()}>{t("discard")}</button></div>
    </Sheet>}
  </>;
}

export default function CaseSuite() {
  const { t } = useTranslation("workbench");
  const [params] = useSearchParams();
  const id = params.get("suite");
  const preserved = new URLSearchParams(params);
  preserved.delete("suite");
  preserved.delete("case");
  const back = "/library" + (preserved.toString() ? "?" + preserved.toString() : "");
  const library = useLibrary(), catalog = useCatalog();
  if (library.error || catalog.error) return <Failure error={library.error ?? catalog.error}
    retry={() => { void library.refetch(); void catalog.refetch(); }} />;
  if (!library.data || !catalog.data) return <Loading />;
  const seed = catalog.data.assets.find(a => a.id === params.get("case") && a.kind === "case" && !a.invalid && a.step_count > 0);
  const item: Suite | undefined = id === "new"
    ? { id:"", scenario:seed?.scenario ?? "", name:"", version:0, case_ids:seed ? [seed.id] : [], updated_at:0 }
    : library.data.suites.find(s => s.id === id);
  if (!item) return <div className="panel blank"><h2>{t("suiteNotFound")}</h2><Link className="button" to={back}>{t("library")}</Link></div>;
  const stars = new Set(library.data.bookmarks.filter(b => b.starred && b.ref.startsWith("scenario:")).map(b => b.ref.slice(9)));
  return <Selection initial={item} assets={catalog.data.assets} stars={stars} back={back} />;
}
