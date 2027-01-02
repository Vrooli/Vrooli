import { useEffect, useRef, useState } from "react";
import { useNavigate, useSearchParams } from "react-router-dom";
import type {
  DraftRevisionSnapshot,
  StudioReturn,
} from "@vrooli/proto-types/content-desk/v1/artifacts/artifacts_pb";
import { Button } from "@vrooli/react-component-library/Button/2";

import { artifactsClient } from "../api/artifacts";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { ExactMedia } from "./StudioReturns";

type Pin = { draftId: string; revisionId: string; collectionId: string };
type Collection = { id: string; name: string; projectId: string };
type Choice = {
  id: string;
  revision: DraftRevisionSnapshot;
  take?: StudioReturn;
  related: StudioReturn[];
  stale: boolean;
  approval: string;
  execution: string;
};

const labels = strings.pages.comparison;

async function resolveChoices(collection: Collection, pins: Pin[], signal: AbortSignal) {
  // A collection pins revisions, never the changing draft projection. Resolve
  // the extra metadata once per draft, even if several revisions were saved.
  const applicable = pins.filter((item) => item.collectionId === collection.id);
  const byDraft = new Map<string, Pin[]>();
  for (const item of applicable) byDraft.set(item.draftId, [...(byDraft.get(item.draftId) || []), item]);
  const groups = await Promise.all(
    [...byDraft.entries()].map(async ([draftId, versions]) => {
      const [state, returns, revisions] = await Promise.all([
        artifactsClient.getReleaseReadiness({ draftId }, { signal }),
        artifactsClient.listStudioReturns({ draftId }, { signal }),
        Promise.all(
          versions.map((pin) =>
            artifactsClient.getDraftRevision({ draftId, revisionId: pin.revisionId }, { signal }),
          ),
        ),
      ]);
      const preview = state.preview;
      if (!preview || preview.draftId !== draftId || preview.projectId !== collection.projectId)
        throw new Error();
      return revisions.flatMap(({ revision }, index) => {
        if (!revision || revision.draftId !== draftId || revision.revisionId !== versions[index]?.revisionId)
          throw new Error();
        const related = returns.results.filter(
          (take) =>
            take.baseRevisionId === revision.revisionId &&
            take.draftId === draftId &&
            take.projectId === collection.projectId &&
            take.campaignId === preview.campaignId,
        );
        const common = {
          revision,
          stale: preview.draftRevisionId !== revision.revisionId,
          approval: state.approval,
          execution: state.execution,
          related,
        };
        const media = related.filter(
          (row) =>
            row.candidate &&
            (row.candidate.mediaType.startsWith("video/") ||
              (row.candidate.mediaType.startsWith("image/") && !row.candidate.role.endsWith("thumbnail"))),
        );
        // A pin with no media is still useful for a wording comparison.
        const choices: Choice[] = media.map((take) => ({ ...common, take, id: take.id }));
        choices.push({ ...common, id: revision.revisionId });
        return choices;
      });
    }),
  );
  const order = ["film", "portrait", "feed", "art"];
  function rank(item: Choice) {
    if (!item.take) return order.length + 1;
    const priority = order.indexOf(item.take.candidate?.role || "");
    return priority < 0 ? order.length : priority;
  }
  return groups.flat().sort((a, b) => rank(a) - rank(b));
}

function SynchronizedPlayback({ pair }: { pair: [Choice, Choice] }) {
  const { t } = useTranslation();
  const container = useRef<HTMLDivElement>(null);
  const [params, setParams] = useSearchParams();
  const at = params.get("at");
  const linked = useRef(false);
  const [position, setPosition] = useState(0);
  const [duration, setDuration] = useState(0);
  const [error, setError] = useState(false);
  const bothVideo = pair.every((item) => item.take?.candidate?.mediaType.startsWith("video/"));
  function videos() {
    return Array.from(container.current?.querySelectorAll("video") || []);
  }
  function pause() {
    linked.current = false;
    videos().forEach((video) => video.pause());
  }
  function seek(value: number) {
    if (!duration) return;
    const seconds = Math.min(Math.max(value, 0), duration);
    pause();
    const updated = new URLSearchParams(params);
    updated.set("at", seconds.toFixed(3));
    if (at === updated.get("at")) {
      videos().forEach((video) => {
        video.currentTime = seconds;
      });
      setPosition(seconds);
    } else setParams(updated, { replace: true, preventScrollReset: true });
  }
  async function play() {
    if (!duration) return;
    setError(false);
    const items = videos();
    if (window.innerWidth < 768) container.current?.scrollIntoView({ block: "start" });
    const time = position + 0.05 >= duration ? 0 : position;
    try {
      linked.current = true;
      await Promise.all(
        items.map((video) => {
          video.muted = true;
          video.currentTime = time;
          return video.play();
        }),
      );
    } catch {
      pause();
      setError(true);
    }
  }
  useEffect(() => {
    if (!bothVideo) return;
    const items = videos();
    const first = items[0];
    if (!first || !items[1]) return;
    const update = () => {
      const end = Math.min(...items.map((video) => video.duration));
      if (Number.isFinite(end) && end > 0) {
        setDuration(end);
        setPosition(Math.min(first.currentTime, end));
        if (linked.current && first.currentTime >= end) {
          linked.current = false;
          items.forEach((video) => video.pause());
        }
      }
    };
    const unlink = () => {
      if (linked.current && items.some((item) => item.ended)) items.forEach((video) => video.pause());
      linked.current = false;
    };
    update();
    items.forEach((item) => {
      item.addEventListener("loadedmetadata", update);
      item.addEventListener("pause", unlink);
    });
    first.addEventListener("timeupdate", update);
    return () => {
      items.forEach((item) => {
        if (!item.paused) item.pause();
        item.removeEventListener("loadedmetadata", update);
        item.removeEventListener("pause", unlink);
      });
      first.removeEventListener("timeupdate", update);
    };
  }, [bothVideo]);
  const validMoment = at === null || (/^\d+(\.\d{1,3})?$/.test(at) && Number(at) <= duration);
  useEffect(() => {
    if (at === null || !duration || !validMoment) return;
    const time = Number(at);
    videos().forEach((video) => {
      video.pause();
      video.currentTime = time;
    });
    setPosition(time);
  }, [at, duration, validMoment]);
  return (
    <div ref={container} className="scroll-mt-14 space-y-4">
      {bothVideo ? (
        <div className="flex flex-wrap items-center gap-2 rounded-control border border-app-border bg-app-background p-3">
          <Button size="sm" disabled={!duration} onClick={() => void play()}>
            {t(labels.play)}
          </Button>
          <Button
            size="sm"
            variant="secondary"
            disabled={!duration}
            onClick={() => seek(videos()[0]?.currentTime ?? position)}
          >
            {t(labels.pause)}
          </Button>
          <input
            type="range"
            min={0}
            max={duration || 1}
            step="0.05"
            disabled={!duration}
            value={position}
            aria-label={t(labels.timeline)}
            className="min-w-32 flex-1"
            onChange={(event) => seek(Number(event.target.value))}
          />
          <span className="text-xs tabular-nums">
            {position.toFixed(2)} / {duration.toFixed(2)} s
          </span>
          {duration > 0 && !validMoment ? <p role="alert">{t(labels.invalidMoment)}</p> : null}
          {error ? <p role="alert">{t(strings.pages.studio.unavailable)}</p> : null}
        </div>
      ) : null}
      <div className="grid min-w-0 gap-2 md:grid-cols-2 md:gap-5">
        {pair.map((item) => {
          const { take, revision } = item;
          return (
            <section
              key={"media:" + item.id}
              className="min-w-0 [overflow-wrap:anywhere]"
              aria-label={revision.creative?.title || revision.body.slice(0, 90)}
            >
              {take ? (
                take.candidate && ["in_review", "released"].includes(take.assetStatus) ? (
                  <ExactMedia
                    paired
                    comparison
                    item={take.candidate}
                    companions={item.related.flatMap((row) =>
                      row.candidate &&
                      row.disposition !== "declined" &&
                      ["in_review", "released"].includes(row.assetStatus)
                        ? [row.candidate]
                        : [],
                    )}
                  />
                ) : (
                  <p role="alert">{t(strings.pages.studio.unavailable)}</p>
                )
              ) : (
                revision.attachments.map((file) => <ExactMedia paired comparison key={file.id} item={file} />)
              )}
            </section>
          );
        })}
        {pair.map((item) => {
          const take = item.take;
          const revision = item.revision;
          return (
            <article key={item.id} className="min-w-0 space-y-3 text-sm [overflow-wrap:anywhere]">
              {item.stale ? (
                <p role="status" className="border-s-2 border-app-primary ps-2 font-medium">
                  {t(labels.historical)}
                </p>
              ) : null}
              <h2 className="font-serif text-2xl leading-snug">
                {revision.creative?.title || revision.body.split("\n")[0]}
              </h2>
              {take ? (
                <p className="text-xs text-app-muted-foreground">
                  {take.assetStatus.replace(/_/g, " ")} · {take.disposition} · {take.candidate?.aspectRatio}
                </p>
              ) : null}
              {take?.correction ? (
                <blockquote className="border-s-2 border-app-border ps-3">{take.correction}</blockquote>
              ) : null}
              {take?.brief ? <p className="leading-relaxed">{take.brief}</p> : null}
              <details className="border-y border-app-border py-3" open={!take}>
                <summary className="cursor-pointer font-semibold">{t(strings.pages.studio.base)}</summary>
                <p className="mt-3 whitespace-pre-wrap leading-relaxed">{revision.body}</p>
                <p className="mt-3 text-xs text-app-muted-foreground">
                  {revision.revisionId} · {take?.candidate?.producerVersion}
                </p>
                {take ? <p className="font-mono text-xs">{take.candidate?.contentSha256}</p> : null}
              </details>
              <p>
                {t(strings.pages.studio.current)} ·{" "}
                {t(strings.pages.studio.authority, {
                  approval: item.approval,
                  execution: item.execution.replace(/_/g, " "),
                })}
              </p>
              <a
                className="inline-block py-2 font-semibold text-app-primary underline"
                href={
                  "?" + new URLSearchParams({ draft: revision.draftId, ...(take ? { take: take.id } : {}) })
                }
              >
                {t(strings.pages.content.open)}
              </a>
            </article>
          );
        })}
      </div>
    </div>
  );
}

export function CollectionComparison({ collection, pins }: { collection: Collection; pins: Pin[] }) {
  const { t } = useTranslation();
  const [params, setParams] = useSearchParams();
  const navigate = useNavigate();
  const [options, setOptions] = useState<Choice[]>();
  const [error, setError] = useState(false);
  useEffect(() => {
    const controller = new AbortController();
    setOptions(undefined);
    setError(false);
    void resolveChoices(collection, pins, controller.signal)
      .then((items) => {
        if (!controller.signal.aborted) setOptions(items);
      })
      .catch(() => {
        if (!controller.signal.aborted) setError(true);
      });
    return () => controller.abort();
  }, [collection, pins]);

  const first = params.get("first");
  const second = params.get("second");
  const left = first ? options?.find((item) => item.id === first) : options?.[0];
  const right = second
    ? options?.find((item) => item.id === second)
    : (options?.find((item) => item.revision.draftId !== left?.revision.draftId) ??
      options?.find((item) => item.id !== left?.id));
  // Landing on a collection materializes an exact pair in history. Refreshing
  // or reopening never substitutes the latest take for a missing selection.
  useEffect(() => {
    if ((!first || !second) && left && right && left.id !== right.id) {
      setParams({ compare: collection.id, first: left.id, second: right.id }, { replace: true });
    }
  }, [collection.id, first, second, left, right, setParams]);
  return (
    <section className="mx-auto w-full max-w-6xl min-w-0 space-y-4 py-2">
      <Button
        variant="secondary"
        size="sm"
        onClick={() => navigate("/content?collection=" + encodeURIComponent(collection.id))}
      >
        {t(strings.pages.studio.back)}
      </Button>
      <header className="space-y-1">
        <p className="text-xs font-semibold uppercase tracking-wider text-app-primary">{t(labels.title)}</p>
        <h1 className="font-serif text-3xl leading-tight">{collection.name}</h1>
        <p className="text-sm text-app-muted-foreground">{t(labels.explainer)}</p>
      </header>
      {error ? (
        <p role="alert">{t(strings.pages.studio.unavailable)}</p>
      ) : options === undefined ? (
        <p role="status">{t(strings.pages.content.loadingAssets)}</p>
      ) : !left || !right || left.id === right.id ? (
        <section className="space-y-3">
          <p role="alert">{t(labels.missing)}</p>
          {options.length >= 2 ? (
            <Button variant="secondary" onClick={() => setParams({ compare: collection.id })}>
              {t(labels.reset)}
            </Button>
          ) : null}
        </section>
      ) : (
        <>
          <div className="grid min-w-0 gap-3 md:grid-cols-2">
            {[left, right].map((current, index) => (
              <label className="grid min-w-0 gap-1 text-xs font-medium" key={index}>
                {t(index ? labels.second : labels.first)}
                <select
                  value={current.id}
                  className="w-full min-w-0 rounded-control border border-app-border bg-app-background p-2 text-sm"
                  onChange={(event) =>
                    setParams({
                      compare: collection.id,
                      first: index ? left.id : event.target.value,
                      second: index ? event.target.value : right.id,
                    })
                  }
                >
                  {options.map((item, order) => (
                    <option key={item.id} value={item.id} disabled={item.id === (index ? left.id : right.id)}>
                      {order + 1} · {item.take?.candidate?.aspectRatio || t(labels.wording)} ·{" "}
                      {item.revision.creative?.title || item.revision.body.slice(0, 100)}
                    </option>
                  ))}
                </select>
              </label>
            ))}
          </div>
          <SynchronizedPlayback key={left.id + ":" + right.id} pair={[left, right]} />
        </>
      )}
    </section>
  );
}
