import { selectors } from "../../consts/selectors";
import { useQuery } from "@tanstack/react-query";
import { LockKeyhole, Plus } from "lucide-react";
import { useState } from "react";
import {
  Link,
  Route,
  Routes,
  useNavigate,
  useParams,
  useSearchParams,
} from "react-router-dom";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import {
  call,
  path,
  url,
  useAction,
  useData,
  type Corpus,
  type Page,
} from "./api";
import { Art, Field, Notice } from "./common";
import { Export } from "./Export";
import { Intake } from "./Intake";
import { Runs } from "./Runs";
import { Samples } from "./Samples";
import "./training.css";

export function Training() {
  return (
    <Routes>
      <Route index element={<Library />} />
      <Route
        path="new"
        element={
          <main className="training">
            <Details />
          </main>
        }
      />
      <Route path=":id/:view?" element={<SetView />} />
    </Routes>
  );
}
function Library() {
  const { t } = useTranslation();

  const sets = useQuery({
    queryKey: ["training", "sets"],
    retry: false,
    queryFn: async ({ signal }) => {
      const entries = new Map<string, Corpus>();
      let offset = 0;
      for (;;) {
        const page = await call<Page<Corpus>>(
          "corpora?archived=true&limit=500&offset=" + String(offset),
          { signal },
        );
        for (const entry of page.items) entries.set(entry.id, entry);
        offset += page.items.length;
        if (!page.items.length || offset >= page.total) break;
      }
      return { items: Array.from(entries.values()) };
    },
  });
  const [params, setParams] = useSearchParams();
  const search = params.get("q") ?? "";
  const filter = params.get("show") ?? "";
  const collecting = params.has("collect");
  function change(key: string, value: string) {
    if (value) params.set(key, value);
    else params.delete(key);
    setParams(params, { replace: true });
  }
  const entries = (sets.data?.items ?? []).filter(
    (c) =>
      c.archived === (filter === "archived") &&
      [c.name, c.description, c.kind]
        .join(" ")
        .toLowerCase()
        .includes(search.trim().toLowerCase()) &&
      (filter !== "review" || !c.train || !c.holdout) &&
      (filter !== "history" || c.jobs?.length),
  );
  return (
    <main className="training tx-library">
      <div className="row">
        <h1 data-testid={selectors.studio.training}>
          {t(strings.studioTraining.trainingSets)}
        </h1>
        <button
          className="outline push"
          onClick={() => {
            change("show", "");
            change("collect", collecting ? "" : "1");
          }}
        >
          {collecting
            ? t(strings.studioTraining.cancel)
            : t(strings.studioTraining.collectData)}
        </button>
        <Link className="primary" to="/training/new">
          <Plus /> {t(strings.studioTraining.newSet)}{" "}
        </Link>
      </div>
      {collecting && (
        <p>
          {t(
            strings.studioTraining
              .chooseASetBelowForTheCollectedWritingOrCreateANew,
          )}{" "}
        </p>
      )}
      <div className="tx-tools">
        <input
          type="search"
          aria-label={t(strings.studioTraining.findATrainingSet)}
          placeholder={t(strings.studioTraining.findASet)}
          value={search}
          onChange={(e) => change("q", e.target.value)}
        />
        <select
          aria-label={t(strings.studioTraining.filterTrainingSets)}
          value={filter}
          onChange={(e) => change("show", e.target.value)}
        >
          <option value="">{t(strings.studioTraining.allSets)}</option>
          <option value="review">
            {t(strings.studioTraining.needsSamples)}
          </option>
          <option value="history">{t(strings.studioTraining.hasRuns)}</option>
          <option value="archived">{t(strings.studioTraining.archived)}</option>
        </select>
        <span className="tr-private">
          <LockKeyhole /> {t(strings.studioTraining.privateLocalTraining)}{" "}
        </span>
      </div>
      <Notice error={sets.error} retry={sets.refetch} />
      {sets.isLoading && (
        <p role="status">{t(strings.studioTraining.loadingTrainingSets)}</p>
      )}
      <div className="tx-grid">
        {entries.map((c) => {
          const needs = !c.train || !c.holdout;
          const allExcluded = c.total > 0 && c.total === c.exclude;
          const destination = c.archived
            ? "details"
            : collecting
              ? "collect"
              : "samples";
          const next =
            c.archived || collecting || needs
              ? destination
              : c.jobs?.length
                ? "history"
                : "train";
          return (
            <article className="tx-entry" key={c.id}>
              <Link className="tx-open" to={url(c, destination)}>
                <Art index={c.art} />
                <span>
                  <span className="tag">
                    {c.kind || t(strings.studioTraining.trainingSet)}
                  </span>
                  <strong>{c.name}</strong>
                  <span className="tr-meta">
                    {c.total.toLocaleString()}{" "}
                    {c.total === 1
                      ? t(strings.studioTraining.oneSample)
                      : t(strings.studioTraining.samples)}{" "}
                    · {allExcluded ? c.exclude : c.holdout}{" "}
                    {t(allExcluded ? strings.studioTraining.excluded : strings.studioTraining.heldOut)}
                  </span>
                </span>
              </Link>
              <div className="tx-foot">
                <span className={needs ? "" : "tx-accepted"}>
                  {c.archived
                    ? t(strings.studioTraining.archived)
                    : needs
                      ? t(strings.studioTraining.needsSamples)
                      : c.jobs?.length
                        ? String(c.jobs.length) +
                          " " +
                          t(strings.studioTraining.runs)
                        : t(strings.studioTraining.ready)}
                </span>
                <Link to={url(c, next)}>
                  {c.archived
                    ? t(strings.studioTraining.restore)
                    : collecting
                      ? t(strings.studioTraining.collect)
                      : needs
                        ? t(strings.studioTraining.review)
                        : c.jobs?.length
                          ? t(strings.studioTraining.history)
                          : t(strings.studioTraining.train2)}{" "}
                  →
                </Link>
              </div>
            </article>
          );
        })}
        {sets.data &&
          !entries.length &&
          (filter || search ? (
            <p>
              {t(strings.studioTraining.noMatchingSets)}{" "}
              <Link className="link" to="/training">
                {t(strings.studioTraining.clearFilters)}{" "}
              </Link>
            </p>
          ) : (
            <article className="tx-entry">
              <Link className="tx-open" to="/training/new">
                <Art index={1} />
                <span>
                  <strong>
                    {t(strings.studioTraining.createYourFirstSet)}
                  </strong>
                  <span className="tr-meta">
                    {t(
                      strings.studioTraining
                        .gatherYourEssaysLettersOrPostsKeepASeparatePieceT,
                    )}{" "}
                  </span>
                </span>
              </Link>
            </article>
          ))}
      </div>
    </main>
  );
}
function Details({ corpus: c }: { corpus?: Corpus }) {
  const { t } = useTranslation();

  const catalog = useData<Page<Corpus>>(
    c ? "" : "corpora?archived=true&limit=1",
  );
  const [choice, setArt] = useState(c?.art);
  const art = choice ?? (catalog.data?.total ?? 0) % 6;
  const action = useAction();
  const navigate = useNavigate();
  return (
    <>
      <Link to="/training" className="tx-back">
        {t(strings.studioTraining.trainingSets2)}{" "}
      </Link>
      <div className="tr-two">
        <section>
          <h2>
            {c
              ? t(strings.studioTraining.setDetails)
              : t(strings.studioTraining.newTrainingSet)}
          </h2>
          <form
            onSubmit={(e) => {
              e.preventDefault();
              const data = {
                ...Object.fromEntries(new FormData(e.currentTarget)),
                art,
              };
              action.run(async (send) => {
                const saved = await send<Corpus>(
                  c ? path(c) : "corpora",
                  data,
                  c?.revision,
                  c ? "PATCH" : "POST",
                );
                await navigate(url(saved));
              });
            }}
          >
            <fieldset disabled={action.busy || c?.archived}>
              <Field
                title={t(strings.studioTraining.setName)}
                name="name"
                testId={selectors.studio.setName}
                value={c?.name}
                placeholder={t(strings.studioTraining.lettersFromThePier)}
                required
              />
              <Field
                title={t(strings.studioTraining.writingFormat)}
                name="kind"
                value={c?.kind}
                placeholder={t(strings.studioTraining.personalEssays)}
              />
              <Field
                title={t(strings.studioTraining.whatShouldThisVoiceGetRight)}
                name="description"
                rows={3}
                value={c?.description}
                placeholder={t(
                  strings.studioTraining.letTheLastLineLandOnADetail,
                )}
              />
              <label>
                {t(strings.studioTraining.cover)}{" "}
                <select
                  value={art}
                  onChange={(e) => setArt(Number(e.target.value))}
                >
                  {[
                    t(strings.studioTraining.cabin),
                    t(strings.studioTraining.lighthouse),
                    t(strings.studioTraining.marsh),
                    t(strings.studioTraining.city),
                    t(strings.studioTraining.harbour),
                    t(strings.studioTraining.night),
                  ].map((name, i) => (
                    <option value={i} key={name}>
                      {name}
                    </option>
                  ))}
                </select>
              </label>
              <div className="row">
                <button className="primary">
                  {c
                    ? t(strings.studioTraining.saveDetails)
                    : t(strings.studioTraining.createSet)}
                </button>
                <Link to={c ? url(c) : "/training"}>
                  {t(strings.studioTraining.cancel)}
                </Link>
              </div>
            </fieldset>
          </form>
          <Notice error={action.error} />
          {c && !c.archived && c.total > 0 && <Export c={c} />}
        </section>
        <section>
          <div id="tx-cover">
            <Art index={art} />
          </div>
          <p className="quiet">
            {t(
              strings.studioTraining
                .addPassagesByHandCopyADraftOrCollectABatchFromYou,
            )}{" "}
          </p>
          {c && (
            <button
              disabled={action.busy}
              className="outline"
              onClick={() =>
                action.run(async (send) => {
                  await send(
                    path(c) + (c.archived ? "/restore" : ""),
                    {},
                    c.revision,
                    c.archived ? "POST" : "DELETE",
                  );
                  await navigate(
                    c.archived ? url(c) : "/training?show=archived",
                  );
                })
              }
            >
              {c.archived
                ? t(strings.studioTraining.restoreSet)
                : t(strings.studioTraining.archiveSet)}
            </button>
          )}
        </section>
      </div>
    </>
  );
}
function SetView() {
  const { t } = useTranslation();

  const tabs = {
    samples: t(strings.studioTraining.samplesTab),
    train: t(strings.studioTraining.train2),
    compare: t(strings.studioTraining.validate),
    history: t(strings.studioTraining.history),
  };
  const { id = "", view = "samples" } = useParams();
  const set = useData<Corpus>("corpora/" + encodeURIComponent(id));
  const c = set.data;
  const section = view in tabs ? view : "samples";
  if (!c)
    return (
      <main className="training">
        <Link to="/training">{t(strings.studioTraining.trainingSets2)}</Link>
        {set.isLoading && (
          <p role="status">{t(strings.studioTraining.loadingSamples)}</p>
        )}
        <Notice error={set.error} retry={set.refetch} />
      </main>
    );
  if (c.archived || view === "details")
    return (
      <main className="training">
        <Details key={c.id} corpus={c} />
      </main>
    );
  return (
    <main key={c.id} className="training">
      <div className="row">
        <Link to="/training" className="tx-back">
          {t(strings.studioTraining.trainingSets2)}{" "}
        </Link>
        <Link className="push" to={url(c, "details")}>
          {t(strings.studioTraining.setDetails)}{" "}
        </Link>
      </div>
      <div className="tx-current">
        <Art index={c.art} />
        <div>
          <span className="tag">
            {c.kind || t(strings.studioTraining.trainingSet)}
          </span>
          <h1>{c.name}</h1>
        </div>
      </div>
      <nav
        aria-label={t(strings.studioTraining.trainingSet)}
        className="tr-tabs"
      >
        {Object.entries(tabs).map(([key, title]) => (
          <Link
            key={key}
            to={url(c, key)}
            aria-current={section === key ? "page" : undefined}
            className={section === key ? "tr-here" : ""}
          >
            {title}
          </Link>
        ))}
      </nav>
      <Notice error={set.error} retry={set.refetch} />
      {view === "add" || view === "collect" ? (
        <Intake key={view} c={c} collect={view === "collect"} />
      ) : section === "samples" ? (
        <Samples c={c} />
      ) : (
        <Runs key={view} c={c} view={view} />
      )}
    </main>
  );
}
