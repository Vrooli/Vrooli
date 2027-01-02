import { ArchiveCollector } from "./ArchiveCollector";
import { useQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { call, path, url, useAction, useData, type Corpus } from "./api";
import { Brief, Offer } from "./CollectionAccess";
import { Body, Summary } from "./CollectionControls";
import {
  record,
  route,
  stamp,
  type AgentCard,
  type Collection,
} from "./collection";
import { Notice } from "./common";
export function CollectionHistory({ c }: { c: Corpus }) {
  const { t } = useTranslation();

  const list = useData<{ items: Collection[] }>(path(c) + "/collections");
  if (list.error) return <Notice error={list.error} retry={list.refetch} />;
  if (!list.data?.items.length) return null;
  return (
    <details className="cc-summary">
      <summary>{t(strings.studioCollector.previousCollections)}</summary>
      {list.data.items.map((item) => (
        <Link replace key={item.id} className="tr-line" to={route(c, item.id)}>
          <b>{item.publication}</b>
          <span className="push">
            {item.status} · {item.accepted}
          </span>
        </Link>
      ))}
    </details>
  );
}
type Preview = {
  accepted: number;
  issues: string[];
  digest: string;
  rows?: { title: string; text: string; sourceId: string }[];
};
function Review({ run, c }: { run: Collection; c: Corpus }) {
  const { t } = useTranslation();

  const action = useAction();
  const navigate = useNavigate();
  const [preview, setPreview] = useState<Preview>();
  const base = path(c) + "/imports/" + encodeURIComponent(run.importId ?? "");
  const stale = run.corpusRevision !== c.revision;
  return (
    <>
      {stale && (
        <p className="tr-issue">
          {t(
            strings.studioCollector
              .theTrainingSetChangedDuringCollectionReviewTheCur,
          )}
        </p>
      )}
      {!preview ? (
        <button
          disabled={stale || action.busy}
          className="outline"
          onClick={() =>
            action.run(async (send) =>
              setPreview(
                await send<Preview>(base + "/preview", {}, run.corpusRevision),
              ),
            )
          }
        >
          {t(
            run.mode === "xArchive"
              ? strings.studioX.preview
              : strings.studioCollector.previewArticles,
          )}
        </button>
      ) : (
        <>
          {preview.rows?.map((row) => (
            <article key={row.sourceId} className="cc-summary">
              <h3>{row.title}</h3>
              <div className="cc-meta">{row.sourceId}</div>
              <div className="cc-text tr-excerpt">{row.text}</div>
            </article>
          ))}
          {preview.issues.map((issue) => (
            <p className="tr-issue" key={issue}>
              {issue}
            </p>
          ))}
          <p>
            {preview.accepted}{" "}
            {t(
              strings.studioCollector
                .newOrUpdatedAllWillBeExcludedUntilYouRecordPermis,
            )}
          </p>
          <button
            className="primary"
            disabled={
              !preview.accepted ||
              !preview.rows?.length ||
              !preview.digest ||
              !!preview.issues.length ||
              action.busy ||
              stale
            }
            onClick={() =>
              action.run(async (send) => {
                await send(
                  base + "/commit",
                  { digest: preview.digest },
                  run.corpusRevision,
                );
                await navigate(url(c) + "?use=exclude", { replace: true });
              })
            }
          >
            {t(
              run.mode === "xArchive"
                ? strings.studioX.add
                : strings.studioCollector.addReviewedArticles,
            )}
          </button>
        </>
      )}
      <Notice error={action.error} />
    </>
  );
}
function Status({ c, run }: AgentCard) {
  const { t } = useTranslation();

  const action = useAction();
  const [offer, setOffer] = useState(false);
  const [confirm, setConfirm] = useState(false);
  const [now, setNow] = useState(Date.now);
  const retry = run.retryAfter ? Date.parse(run.retryAfter) : 0;
  const expires = Date.parse(run.deadline);
  useEffect(() => {
    const next = retry > now ? retry : expires;
    if (next <= now || !Number.isFinite(next)) return;
    const timer = window.setTimeout(
      () => setNow(Date.now()),
      Math.min(86400000, next - now + 100),
    );
    return () => window.clearTimeout(timer);
  }, [retry, expires, now]);
  const x = run.mode === "xArchive";
  const waiting = run.status === "partial" || run.status === "paused";
  if (offer && waiting && expires > now && now >= retry)
    return x ? (
      <ArchiveCollector c={c} run={run} back={() => setOffer(false)} />
    ) : (
      <Offer c={c} scope={run} run={run} back={() => setOffer(false)} />
    );
  const stop = run.status === "cancelled" || run.committed;
  function update(op: "finish" | "cancel") {
    action.run(async (send) => {
      await send(record(run.id) + "/" + op, {}, run.revision);
      setConfirm(false);
    });
  }
  return (
    <Body
      title={t(
        x ? strings.studioX.tab : strings.studioCollector.collectionAgent,
      )}
      actions={
        <>
          <Link to={url(c, "collect")} replace>
            {t(strings.studioCollector.allCollections)}
          </Link>
          {stop ? (
            <Link className="primary" to={url(c)} replace>
              {t(strings.studioCollector.done)}
            </Link>
          ) : (
            waiting && (
              <button
                className="primary"
                disabled={
                  action.busy ||
                  expires <= now ||
                  retry > now ||
                  run.pages >= run.pageLimit ||
                  run.accepted >= run.limit ||
                  run.corpusRevision !== c.revision
                }
                onClick={() => setOffer(true)}
              >
                {t(
                  x
                    ? strings.studioX.resume
                    : strings.studioCollector.shareAnArticle,
                )}
              </button>
            )
          )}
        </>
      }
    >
      <Summary scope={run} c={c} />
      <h3 aria-live="polite">
        {run.committed ? t(strings.studioTraining.alreadyImported) : run.status}
      </h3>
      {run.status === "reading" && (
        <progress aria-label={t(strings.studioCollector.readingArticle)} />
      )}
      <p>
        {run.pages}{" "}
        {t(x ? strings.studioX.batches : strings.studioCollector.pages)}{" "}
        {run.accepted} {t(strings.studioCollector.accepted)} {run.excluded}{" "}
        {t(strings.studioCollector.excluded)}
      </p>
      {run.lastSourceId && (
        <p className="cc-meta">
          {t(x ? strings.studioX.last : strings.studioCollector.lastArticle)}{" "}
          {run.lastSourceId}
        </p>
      )}
      {run.reason && <p className="tr-issue">{run.reason}</p>}
      {run.gaps?.map((gap, i) => (
        <p key={i}>{gap}</p>
      ))}
      {waiting && (
        <>
          <p>
            {t(
              x
                ? run.pages >= run.pageLimit
                  ? strings.studioX.restart
                  : strings.studioX.again
                : strings.studioCollector
                    .eachAdditionalArticleRequiresAFreshTabShareYouCan,
            )}
          </p>
          {retry > now && (
            <p className="cc-meta">{stamp(new Date(retry).toISOString())}</p>
          )}
          {expires <= now && (
            <p className="tr-issue">
              {t(
                x
                  ? strings.studioX.restart
                  : strings.studioCollector
                      .theCollectionWindowHasEndedStartAnotherCollection,
              )}
            </p>
          )}
          {!!run.accepted && (
            <button
              className="primary"
              disabled={action.busy || run.corpusRevision !== c.revision}
              onClick={() => update("finish")}
            >
              {t(strings.studioCollector.finishAndReview)}
            </button>
          )}
        </>
      )}
      {run.status === "review" && !run.committed && run.importId && (
        <Review c={c} run={run} />
      )}
      {!stop && (
        <div className="row">
          {confirm ? (
            <>
              <button
                disabled={action.busy}
                className="outline"
                onClick={() => update("cancel")}
              >
                {t(
                  x
                    ? strings.studioX.discard
                    : strings.studioCollector.discardStagedArticlesAndStop,
                )}
              </button>
              <button onClick={() => setConfirm(false)}>
                {t(strings.studioCollector.keepCollecting)}
              </button>
            </>
          ) : (
            <button className="link" onClick={() => setConfirm(true)}>
              {t(strings.studioCollector.stopCollection)}
            </button>
          )}
        </div>
      )}
      <Notice error={action.error} />
    </Body>
  );
}
export function CollectionAgent({ c, id }: { c: Corpus; id: string }) {
  const { t } = useTranslation();

  const query = useQuery({
    queryKey: ["training", record(id)],
    queryFn: ({ signal }) => call<Collection>(record(id), { signal }),
    enabled: id !== "new" && id !== "x-archive",
    refetchInterval: ({ state }) =>
      state.data?.status === "reading" ? 2500 : false,
    retry: false,
    gcTime: 0,
  });
  if (id === "x-archive") return <ArchiveCollector c={c} />;
  if (id === "new") return <Brief c={c} />;
  if (query.data?.corpusId === c.id && !query.error)
    return <Status c={c} run={query.data} />;
  return (
    <Body
      title={t(strings.studioCollector.collectionAgent)}
      actions={
        <Link to={url(c, "collect")} replace>
          {t(strings.studioCollector.allCollections)}
        </Link>
      }
    >
      <Notice error={query.error} retry={query.refetch} />
      {query.isLoading ? (
        <p>{t(strings.studioCollector.loadingCollection)}</p>
      ) : (
        !query.error && (
          <p>
            {t(strings.studioCollector.thisCollectionBelongsToADifferentSet)}
          </p>
        )
      )}
    </Body>
  );
}
