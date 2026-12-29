import { FileText, PenLine, Plus } from "lucide-react";
import { useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import {
  type Corpus,
  type Page,
  type Sample,
  path,
  url,
  useAction,
  useData,
  uses,
} from "./api";
import { Notice } from "./common";
import { SampleEditor } from "./SampleEditor";

function words(s: string) {
  return s.match(/\S+/gu)?.length ?? 0;
}
function Rhythm({ text }: { text: string }) {
  const { t } = useTranslation();

  const lengths = (text.match(/[^.!?。！？\n]+[.!?。！？]*/gu) ?? [])
    .map(words)
    .filter(Boolean);
  const sample = lengths.slice(0, 50);
  const max = Math.max(...sample, 1);
  return (
    <div className="tr-lengths">
      <div
        className="tr-meter"
        role="img"
        aria-label={
          t(strings.studioTraining.wordsFirst) +
          " " +
          String(sample.length) +
          ". " +
          sample.join(", ")
        }
      >
        {sample.map((n, i) => (
          <i
            key={i}
            title={String(n) + " " + t(strings.studioTraining.words)}
            style={{ height: String(Math.max(4, (100 * n) / max)) + "%" }}
          />
        ))}
      </div>
      <span>
        {lengths.length}{" "}
        {lengths.length === 1
          ? t(strings.studioTraining.sentence)
          : t(strings.studioTraining.sentences)}
        <br />
        {(lengths.reduce((a, b) => a + b, 0) / (lengths.length || 1)).toFixed(
          1,
        )}{" "}
        {t(strings.studioTraining.wordsOnAverage)}{" "}
      </span>
    </div>
  );
}
function approved(s: Sample) {
  return (
    !s.withdrawn &&
    s.localInference &&
    !!s.authorId &&
    !!s.evidence &&
    ["permission", "own"].includes(s.rights)
  );
}
const labels = {
  train: strings.studioTraining.train2,
  holdout: strings.studioTraining.testOnly,
  exclude: strings.studioTraining.excluded2,
};
const hints = {
  train: strings.studioTraining.teachHint,
  holdout: strings.studioTraining.testHint,
  exclude: strings.studioTraining.excludeHint,
};
function Specimen({ c, x, edit }: { c: Corpus; x: Sample; edit: () => void }) {
  const { t } = useTranslation();

  const action = useAction();
  const route = path(c) + "/samples/" + encodeURIComponent(x.id);
  return (
    <article className="tr-sheet">
      <div className="row">
        <span className="tag">
          {x.sourceKind} {x.authorId && " · " + x.authorId}
        </span>
        {!x.archived && !x.withdrawn && (
          <button className="push" onClick={edit}>
            <PenLine /> {t(strings.studioTraining.editCopy)}{" "}
          </button>
        )}
      </div>
      <h2>{x.title}</h2>
      <div className="tr-excerpt">{x.text}</div>
      <Rhythm text={x.text} />
      {x.archived ? (
        <button
          className="outline"
          disabled={action.busy}
          onClick={() =>
            action.run(async (send) => {
              await send(route + "/restore", {}, c.revision);
            })
          }
        >
          {t(strings.studioTraining.restoreSample)}{" "}
        </button>
      ) : x.withdrawn ? (
        <p className="tr-issue">
          {t(strings.studioTraining.permissionWithdrawn)}
        </p>
      ) : (
        <>
          <p className={approved(x) ? "quiet" : "tr-issue"}>
            {approved(x)
              ? (x.rights === "own"
                  ? t(strings.studioTraining.myOwnWriting)
                  : t(strings.studioTraining.permissionRecorded)) +
                " · " +
                x.evidence
              : t(strings.studioTraining.permissionHint)}
          </p>
          <div className="tr-uses">
            {Object.entries(uses).map(([key, label]) => (
              <button
                key={key}
                aria-pressed={x.use === key}
                disabled={action.busy || (!approved(x) && key !== "exclude")}
                className={x.use === key ? "tr-on" : ""}
                onClick={() => {
                  if (key !== x.use)
                    action.run(async (send) => {
                      await send(route, { use: key }, c.revision, "PATCH");
                    });
                }}
              >
                {t(label)}
              </button>
            ))}
          </div>
          <p className="quiet">{t(hints[x.use])}</p>
        </>
      )}
      <Notice error={action.error} />
    </article>
  );
}
function Bulk({
  c,
  items,
  done,
}: {
  c: Corpus;
  items: Sample[];
  done: () => void;
}) {
  const { t } = useTranslation();

  const [selection, setSelection] = useState<string[]>([]);
  const [revision] = useState(c.revision);
  const [use, setUse] = useState("exclude");
  const action = useAction();
  const picked = items.filter((item) => selection.includes(item.id));
  return (
    <div className="tr-two">
      <section>
        <h2>{t(strings.studioTraining.reviewInBulk)}</h2>
        <p>{t(strings.studioTraining.chooseSamplesOnThisPage)}</p>
        <button
          className="link"
          onClick={() =>
            setSelection(
              items.filter((x) => !x.withdrawn && !x.archived).map((x) => x.id),
            )
          }
        >
          {t(strings.studioTraining.selectAll)}{" "}
        </button>
        <button onClick={() => setSelection([])}>
          {t(strings.studioTraining.clear)}
        </button>
        <div className="tr-batch">
          {items.map((x) => (
            <label key={x.id} className="tr-check">
              <input
                type="checkbox"
                disabled={x.withdrawn || x.archived}
                checked={selection.includes(x.id)}
                onChange={(e) =>
                  setSelection(
                    e.target.checked
                      ? [...selection, x.id]
                      : selection.filter((k) => k !== x.id),
                  )
                }
              />
              {x.title} · {t(labels[x.use])}
            </label>
          ))}
        </div>
      </section>
      <section>
        <h3>
          {selection.length} {t(strings.studioTraining.selected)}
        </h3>
        <label>
          {t(strings.studioTraining.moveTo)}{" "}
          <select value={use} onChange={(e) => setUse(e.target.value)}>
            {Object.entries(uses).map(([key, label]) => (
              <option key={key} value={key}>
                {t(label)}
              </option>
            ))}
          </select>
        </label>
        {use !== "exclude" && picked.some((x) => !approved(x)) && (
          <p className="tr-issue">
            {t(strings.studioTraining.recordPermissionOnEachCopyFirst)}
          </p>
        )}
        <button
          className="primary"
          disabled={
            action.busy ||
            !selection.length ||
            picked.length !== selection.length ||
            (use !== "exclude" && picked.some((x) => !approved(x)))
          }
          onClick={() =>
            action.run(async (send) => {
              await send(path(c) + "/bulk", { ids: selection, use }, revision);
              done();
            })
          }
        >
          {t(strings.studioTraining.applyTo)} {selection.length}{" "}
          {t(strings.studioTraining.samples)}{" "}
        </button>
        <button onClick={done}>{t(strings.studioTraining.cancel)}</button>
        <Notice error={action.error} />
      </section>
    </div>
  );
}
export function Samples({ c }: { c: Corpus }) {
  const { t } = useTranslation();

  const [params, setParams] = useSearchParams();
  const [edit, setEdit] = useState<Sample>();
  const [bulk, setBulk] = useState(false);
  const query = params.get("q") ?? "";
  const filter = params.get("use") ?? "";
  const offset = Math.max(0, Number(params.get("offset")) || 0);
  const selected = params.get("sample");
  const archived = filter === "archived";
  const page = useData<Page<Sample>>(
    path(c) +
      "/samples?" +
      new URLSearchParams({
        limit: "40",
        offset: String(offset),
        q: query,
        use: archived ? "" : filter,
        archived: archived ? "only" : "false",
      }).toString(),
  );
  const items = (page.data?.items ?? []).filter((x) => x.archived === archived);
  const x = items.find((x) => x.id === selected) ?? items[0];
  function update(key: string, value: string) {
    if (key !== "sample") params.delete("sample");
    if (key === "use" || key === "q") params.delete("offset");
    if (value) params.set(key, value);
    else params.delete(key);
    setParams(params, { replace: key === "q" });
  }
  if (edit)
    return <SampleEditor c={c} x={edit} done={() => setEdit(undefined)} />;
  if (bulk) return <Bulk c={c} items={items} done={() => setBulk(false)} />;
  return (
    <>
      <div className="tr-sampletop">
        <div className="row">
          <h2>{t(strings.studioTraining.writingSamples)}</h2>
          <Link className="outline" to={url(c, "add")}>
            <Plus /> {t(strings.studioTraining.addSamples)}{" "}
          </Link>
          <Link className="outline" to={url(c, "collect")}>
            {t(strings.studioTraining.collectData)}{" "}
          </Link>
          <Link className="primary push" to={url(c, "train")}>
            {t(strings.studioTraining.train)}{" "}
          </Link>
        </div>
        <div className="tr-balance">
          <div>
            {c.train} {t(strings.studioTraining.toTrain)} <span>·</span>{" "}
            {c.holdout} {t(strings.studioTraining.heldOut)} <span>·</span>{" "}
            {c.exclude} {t(strings.studioTraining.excluded)}{" "}
          </div>
          <span className="tr-meta">
            {t(strings.studioTraining.revision2)} {c.revision}
          </span>
        </div>
      </div>
      {c.manifest && (
        <div className="tx-banner">
          {t(strings.studioTraining.datasetVerified)}
          <Link to={url(c, "train")} className="push">
            {t(strings.studioTraining.previewRun)}
          </Link>
        </div>
      )}
      {!!c.jobs?.length && (
        <div className="tx-banner">
          <span className="tag">{t(strings.studioTraining.latestRun)}</span>
          <span>{c.jobs[0]}</span>
          <Link to={url(c, "history")} className="push">
            {t(strings.studioTraining.checkStatus)}{" "}
          </Link>
        </div>
      )}
      {(!c.train || !c.holdout) && (
        <p className="tr-issue">
          {t(
            strings.studioTraining
              .chooseOnePieceToTeachTheVoiceAndKeepASeparateOneA,
          )}{" "}
        </p>
      )}
      {items.length > 1 && !archived && (
        <button className="link" onClick={() => setBulk(true)}>
          {t(strings.studioTraining.reviewInBulk)}{" "}
        </button>
      )}
      <div
        className={
          "tr-split " + (selected && x?.id === selected ? "tr-reading" : "")
        }
      >
        <section className="tr-stack">
          <div className="tr-filter">
            <input
              aria-label={t(strings.studioTraining.findASample)}
              placeholder={t(strings.studioTraining.findASample)}
              type="search"
              value={query}
              onChange={(e) => update("q", e.target.value)}
            />
            <select
              aria-label={t(strings.studioTraining.filterSamples)}
              value={filter}
              onChange={(e) => update("use", e.target.value)}
            >
              <option value="">{t(strings.studioTraining.all)}</option>
              <option value="train">{t(strings.studioTraining.train2)}</option>
              <option value="holdout">
                {t(strings.studioTraining.heldOut2)}
              </option>
              <option value="exclude">
                {t(strings.studioTraining.excluded2)}
              </option>
              <option value="archived">
                {t(strings.studioTraining.archived)}
              </option>
            </select>
          </div>
          <Notice error={page.error} retry={page.refetch} />
          {page.isLoading && (
            <p role="status">{t(strings.studioTraining.loadingSamples)}</p>
          )}
          {page.data && (offset > 0 || page.data.total > 40) && (
            <div className="row">
              <button
                disabled={!offset}
                onClick={() => update("offset", String(offset - 40))}
              >
                {t(strings.studioTraining.previous)}{" "}
              </button>
              {offset + 1}–{offset + items.length}{" "}
              {t(strings.studioTraining.of)} {page.data.total}
              <button
                disabled={offset + 40 >= page.data.total}
                onClick={() => update("offset", String(offset + 40))}
              >
                {t(strings.studioTraining.next)}{" "}
              </button>
            </div>
          )}
          {items.map((item) => (
            <button
              key={item.id}
              className={"tr-sample " + (x === item ? "tr-chosen" : "")}
              onClick={() => update("sample", item.id)}
            >
              <FileText />
              <span>
                <b>{item.title}</b>
                <span className="tr-meta">
                  {item.sourceKind} · {words(item.text)}{" "}
                  {t(strings.studioTraining.words)}{" "}
                </span>
              </span>
              <span
                className={"tr-use " + (item.use === "holdout" ? "tr-u1" : "")}
              >
                {item.withdrawn
                  ? t(strings.studioTraining.withdrawn)
                  : t(labels[item.use])}
              </span>
            </button>
          ))}
          {page.data && !x && (
            <p className="quiet">
              {c.total || filter || query
                ? t(strings.studioTraining.noResults)
                : t(strings.studioTraining.emptySamples)}
            </p>
          )}
        </section>
        {x && (
          <section className="tr-detail">
            <button onClick={() => update("sample", "")} className="tr-back">
              {t(strings.studioTraining.allSamples)}{" "}
            </button>
            <Specimen key={x.id} c={c} x={x} edit={() => setEdit(x)} />
          </section>
        )}
      </div>
    </>
  );
}
