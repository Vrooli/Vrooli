import { useEffect, useState } from "react";
import { useNavigate, useSearchParams } from "react-router-dom";
import type {
  Draft,
  DraftAttachment,
  DraftCurrentRevision,
  DraftRevisionSnapshot,
  GetReleaseReadinessResponse,
  StudioReturn,
} from "@vrooli/proto-types/content-desk/v1/artifacts/artifacts_pb";
import { Button } from "@vrooli/react-component-library/Button/2";

import { artifactsClient } from "../api/artifacts";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

const labels = strings.pages.studio;
type Source = { current: DraftCurrentRevision; state: GetReleaseReadinessResponse; takes: StudioReturn[] };

function peerPath(path: string) {
  return new URL("./embedded/" + path, document.baseURI).toString();
}

async function studioURL(
  scenario: "prose-studio" | "asset-studio",
  route: string,
  query: Record<string, string>,
) {
  const response = await fetch(peerPath(scenario + "/external-url"));
  if (!response.ok) throw new Error();
  const result = await response.json();
  const url = new URL(result.url);
  if (
    result.scenario !== scenario ||
    !["http:", "https:"].includes(url.protocol) ||
    url.username ||
    url.password
  )
    throw new Error();
  const path = new URL(route, url);
  path.search = new URLSearchParams(query).toString();
  return path.href;
}

// Comparison pins still require the original bytes. A publishing preview
// supplies the additional release version and fails after withdrawal.
function mediaURL(item: DraftAttachment, comparison: boolean) {
  const query = comparison
    ? new URLSearchParams({ preview_sha256: item.contentSha256 })
    : new URLSearchParams({ release_version: item.releaseVersion, content_sha256: item.contentSha256 });
  return peerPath("asset-studio/api/v1/assets/" + encodeURIComponent(item.assetId) + "/content?" + query);
}

function CaptionText({ src }: { src: string }) {
  const { t } = useTranslation();
  const [text, setText] = useState("");
  useEffect(() => {
    const controller = new AbortController();
    void fetch(src, { signal: controller.signal })
      .then((response) => {
        if (!response.ok || !response.headers.get("Content-Type")?.startsWith("text/vtt")) throw new Error();
        return response.text();
      })
      .then((value) => {
        if (!controller.signal.aborted) setText(value);
      })
      .catch(() => {
        if (!controller.signal.aborted) setText(t(labels.unavailable));
      });
    return () => controller.abort();
  }, [src, t]);
  return (
    <pre className="max-h-96 overflow-auto whitespace-pre-wrap rounded-control border border-app-border p-3 text-xs">
      {text}
    </pre>
  );
}

export function ExactMedia({
  item,
  comparison = false,
  companions = [],
  paired = false,
}: {
  item: DraftAttachment;
  comparison?: boolean;
  companions?: DraftAttachment[];
  paired?: boolean;
}) {
  const { t } = useTranslation();
  const [failed, setFailed] = useState(false);
  const src = mediaURL(item, comparison);
  const related = companions.filter(
    (other) =>
      item.producerVersion &&
      other.producerVersion === item.producerVersion &&
      other.producingScenario === item.producingScenario &&
      other.contentSha256,
  );
  const poster = related.find(
    (other) => other.mediaType.startsWith("image/") && other.role.endsWith("thumbnail"),
  );
  const track = related.find((other) => other.mediaType === "text/vtt");
  if (!item.contentSha256 || (!comparison && !item.releaseVersion) || failed)
    return <p role="alert">{t(labels.unavailable)}</p>;
  if (item.mediaType === "text/vtt") return <CaptionText src={src} />;
  const className = paired
    ? "mx-auto max-h-[28dvh] w-full object-contain md:max-h-[54dvh]"
    : "mx-auto max-h-[60dvh] w-full object-contain";
  return (
    <figure className="min-w-0 space-y-2">
      <div className="overflow-hidden rounded-control bg-neutral-950">
        {item.mediaType.startsWith("video/") ? (
          <video
            controls
            playsInline
            preload="metadata"
            className={className}
            src={src}
            poster={poster ? mediaURL(poster, comparison) : undefined}
            aria-label={item.altText}
            onError={() => setFailed(true)}
          >
            {track ? (
              <track
                kind="captions"
                srcLang={track.language}
                label={track.altText}
                src={mediaURL(track, comparison)}
                default={!paired}
              />
            ) : null}
          </video>
        ) : (
          <img alt={item.altText} className={className} src={src} onError={() => setFailed(true)} />
        )}
      </div>
      <figcaption
        className={
          paired ? "sr-only md:not-sr-only md:text-sm md:leading-relaxed" : "text-sm leading-relaxed"
        }
      >
        {item.altText}
      </figcaption>
    </figure>
  );
}

// A cut owns only its own companion files. Keep unrelated versions and
// additional takes independently reachable, even when labels coincide.
function TakePicker({
  items,
  selected,
  choose,
}: {
  items: StudioReturn[];
  selected?: StudioReturn;
  choose(id: string): void;
}) {
  const { t } = useTranslation();
  const sets: StudioReturn[][] = [];
  const roles = ["film", "portrait", "feed", "art"];
  const rank = (take: StudioReturn) => {
    const order = roles.indexOf(take.candidate?.role || "");
    return order < 0 ? roles.length : order;
  };
  for (const row of [...items].sort((a, b) => rank(a) - rank(b))) {
    const item = row.candidate;
    const companion = item?.mediaType === "text/vtt" || item?.role.endsWith("thumbnail");
    const group =
      companion && item?.producerVersion
        ? sets.find(
            ([first]) =>
              first?.candidate?.mediaType.startsWith("video/") &&
              first.baseRevisionId === row.baseRevisionId &&
              first.candidate.producerVersion === item.producerVersion &&
              first.candidate.producingScenario === item.producingScenario,
          )
        : undefined;
    if (group) group.push(row);
    else sets.push([row]);
  }
  const activeGroup = sets.find((group) => group.some((row) => row.id === selected?.id));
  return (
    <div className="space-y-3">
      <div role="group" aria-label={t(labels.compare)} className="flex flex-wrap gap-2">
        {sets.map((group, index) => {
          const first = group[0];
          if (!first) return null;
          const role = first.candidate?.role;
          const title =
            role === "film"
              ? t(labels.landscape)
              : role === "portrait"
                ? t(labels.portrait)
                : role === "feed"
                  ? t(labels.feed)
                  : role === "art"
                    ? t(labels.art)
                    : role;
          const repeat = sets.filter(([item]) => item?.candidate?.role === role).length > 1;
          return (
            <Button
              size="sm"
              key={first.id}
              data-take={first.id}
              aria-pressed={group === activeGroup}
              variant={group === activeGroup ? "primary" : "secondary"}
              onClick={() => choose(first.id)}
            >
              {title}
              {repeat ? " " + (index + 1) : ""}
            </Button>
          );
        })}
      </div>
      {activeGroup && activeGroup.length > 1 ? (
        <div
          role="group"
          aria-label={t(labels.media)}
          className="flex flex-wrap gap-4 border-b border-app-border"
        >
          {[...activeGroup]
            .sort((a, b) => (a.candidate?.position || 0) - (b.candidate?.position || 0))
            .map((row) => {
              const item = row.candidate;
              const label = item?.mediaType.startsWith("video/")
                ? t(labels.film)
                : item?.mediaType === "text/vtt"
                  ? t(labels.captions)
                  : t(labels.thumbnail);
              return (
                <button
                  type="button"
                  key={row.id}
                  data-companion={row.id}
                  aria-pressed={row.id === selected?.id}
                  className="min-h-10 border-b-2 border-transparent px-1 text-sm text-app-muted-foreground hover:text-app-foreground focus-visible:outline-offset-2 aria-pressed:border-app-primary aria-pressed:font-semibold aria-pressed:text-app-foreground"
                  onClick={() => choose(row.id)}
                >
                  {label}
                </button>
              );
            })}
        </div>
      ) : null}
    </div>
  );
}

function TakeComparison({
  take,
  takes,
  current,
  state,
  onChange,
}: {
  take: StudioReturn;
  takes: StudioReturn[];
  current: DraftCurrentRevision;
  state: GetReleaseReadinessResponse;
  onChange(): void;
}) {
  const { t } = useTranslation();
  const [base, setBase] = useState<DraftRevisionSnapshot>();
  const [issue, setIssue] = useState("");
  const [inspection, setInspection] = useState("");
  useEffect(() => {
    if (!take.candidate?.assetId || !take.candidate.contentSha256) return;
    let active = true;
    void studioURL("asset-studio", "/inspect", {
      asset: take.candidate.assetId,
      sha256: take.candidate.contentSha256,
    })
      .then((url) => {
        if (active) setInspection(url);
      })
      .catch(() => {
        if (active) setInspection("");
      });
    return () => {
      active = false;
    };
  }, [take.candidate]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const fresh = take.baseRevisionId === current.revisionId;
  const candidate = take.candidate;
  const available = take.assetStatus === "in_review" || take.assetStatus === "released";
  const pending = take.disposition === "pending";
  const canAdopt =
    fresh &&
    pending &&
    take.assetStatus === "released" &&
    !!candidate?.releaseVersion &&
    !!candidate.rightsRef;
  const [companions, setCompanions] = useState<string[]>([]);
  const related = takes
    .filter(
      (row) =>
        row.id !== take.id &&
        !!candidate?.producerVersion &&
        row.candidate?.producerVersion === candidate.producerVersion &&
        row.candidate?.producingScenario === candidate.producingScenario &&
        row.baseRevisionId === take.baseRevisionId &&
        row.disposition !== "declined" &&
        ["in_review", "released"].includes(row.assetStatus),
    )
    .sort((a, b) => (a.candidate?.position || 0) - (b.candidate?.position || 0));
  const selected = state.preview?.attachments.find((item) => item.position === candidate?.position);
  useEffect(() => {
    if (fresh) return;
    const controller = new AbortController();
    void artifactsClient
      .getDraftRevision(
        { draftId: take.draftId, revisionId: take.baseRevisionId },
        { signal: controller.signal },
      )
      .then(({ revision }) => {
        if (
          !controller.signal.aborted &&
          revision?.revisionId === take.baseRevisionId &&
          revision.draftId === take.draftId
        )
          setBase(revision);
      })
      .catch(() => {
        if (!controller.signal.aborted) setError(t(labels.unavailable));
      });
    return () => controller.abort();
  }, [fresh, take.draftId, take.baseRevisionId, t]);

  async function decide(disposition: "adopted" | "declined") {
    if (busy || !pending || !candidate || (disposition === "adopted" ? !canAdopt : !issue.trim())) return;
    setBusy(true);
    setError("");
    try {
      const bodySha256 = fresh
        ? current.bodySha256
        : base
          ? Array.from(
              new Uint8Array(await crypto.subtle.digest("SHA-256", new TextEncoder().encode(base.body))),
              (byte) => byte.toString(16).padStart(2, "0"),
            ).join("")
          : "";
      const guard = {
        draftId: take.draftId,
        revisionId: take.baseRevisionId,
        bodySha256,
        idempotencyKey: "take:" + take.id + ":" + disposition,
      };
      const chosen =
        disposition === "adopted"
          ? related
              .filter((row) => companions.includes(row.id))
              .map((row) => ({ returnId: row.id, expectedReleaseVersion: row.candidate?.releaseVersion }))
          : [];
      const response = await artifactsClient.decideStudioReturn({
        companions: chosen,
        guard,
        returnId: take.id,
        disposition,
        correction: issue,
        expectedReleaseVersion: disposition === "adopted" ? candidate.releaseVersion : "",
      });
      if (!response.result || response.result.id !== take.id || response.result.disposition !== disposition)
        throw new Error(t(labels.unavailable));
      onChange();
    } catch (caught) {
      setError(caught instanceof Error ? caught.message : t(labels.unavailable));
      setBusy(false);
    }
  }
  if (!candidate) return <p role="alert">{t(labels.unavailable)}</p>;
  return (
    <section className="min-w-0 space-y-4 text-sm [overflow-wrap:anywhere]">
      {available ? (
        <ExactMedia
          item={candidate}
          comparison
          companions={related.flatMap((row) => (row.candidate ? [row.candidate] : []))}
        />
      ) : (
        <p role="alert">{t(labels.unavailable)}</p>
      )}
      <div className="flex flex-wrap gap-x-3 gap-y-1 border-y border-app-border py-2 text-xs">
        <strong>
          {take.assetStatus === "in_review" ? t(labels.inReview) : take.assetStatus.replace(/_/g, " ")}
        </strong>
        {!pending ? <span>{take.disposition}</span> : null}
        <span>
          {candidate.width ? candidate.width + " × " + candidate.height : candidate.mediaType} ·{" "}
          {candidate.aspectRatio}
        </span>
        {take.assetStatus !== "in_review" ? (
          <span>{candidate.rightsRef || t(labels.rightsMissing)}</span>
        ) : null}
      </div>
      {inspection && available ? (
        <a
          target="_blank"
          rel="noreferrer"
          className="inline-block py-1 font-medium text-app-primary underline"
          href={inspection}
        >
          {t(labels.inspect)}
        </a>
      ) : null}
      {take.brief ? <p className="leading-relaxed">{take.brief}</p> : null}
      {!fresh ? (
        <section className="space-y-2 rounded-control border border-app-border p-3">
          <strong>{pending ? t(labels.stale) : t(labels.source)}</strong>
          {base ? (
            <>
              <h4>{t(labels.base)}</h4>
              <p className="whitespace-pre-wrap">{base.body}</p>
              {base.attachments.map((item) => (
                <ExactMedia key={item.contentSha256} item={item} comparison />
              ))}
            </>
          ) : null}
          <h4>{t(labels.current)}</h4>
          <p className="whitespace-pre-wrap">{current.body}</p>
        </section>
      ) : null}
      {selected && pending ? (
        <details>
          <summary className="cursor-pointer">{t(labels.replacing)}</summary>
          <ExactMedia key={selected.contentSha256} item={selected} />
        </details>
      ) : null}
      <details>
        <summary className="cursor-pointer">{t(labels.source)}</summary>
        <p className="mt-2">
          {candidate.producingScenario} · {candidate.producerVersion}
        </p>
        <p className="font-mono text-xs">{candidate.contentSha256}</p>
        <p>
          {t(labels.base)} · {take.baseRevisionId}
        </p>
        {take.revisionId ? (
          <p>
            {t(labels.successor)} · {take.revisionId}
          </p>
        ) : null}
      </details>
      {take.correction ? (
        <blockquote className="whitespace-pre-wrap border-s-2 border-app-border ps-3">
          {take.correction}
        </blockquote>
      ) : null}
      {pending ? (
        <div className="space-y-3">
          {canAdopt && candidate.mediaType.startsWith("video/")
            ? related
                .filter((row) => row.disposition === "pending" && row.assetStatus === "released")
                .map((row) => (
                  <label className="flex items-center gap-2" key={row.id}>
                    <input
                      type="checkbox"
                      checked={companions.includes(row.id)}
                      onChange={(event) =>
                        setCompanions(
                          event.target.checked
                            ? [...companions, row.id]
                            : companions.filter((id) => id !== row.id),
                        )
                      }
                    />
                    {row.candidate?.role} · {row.candidate?.altText}
                  </label>
                ))
            : null}
          <label className="grid gap-2">
            <span>{t(labels.feedback)}</span>
            <textarea
              className="min-h-16 rounded-control border border-app-border bg-app-background p-2"
              value={issue}
              onChange={(event) => setIssue(event.target.value)}
            />
          </label>
          <div className="flex flex-wrap gap-2">
            <Button
              size="sm"
              variant="secondary"
              disabled={busy || !issue.trim() || (!fresh && !base)}
              onClick={() => void decide("declined")}
            >
              {t(labels.decline)}
            </Button>
            <Button size="sm" disabled={busy || !canAdopt} onClick={() => void decide("adopted")}>
              {t(labels.adopt)}
            </Button>
          </div>
          <p className="text-xs text-app-muted-foreground">{t(labels.adoptionEffect)}</p>
        </div>
      ) : null}
      {error ? <p role="alert">{error}</p> : null}
    </section>
  );
}

export function StudioReturns({
  draft,
  project,
  onChange,
}: {
  draft: Draft;
  project: string;
  onChange(): void;
}) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [params, setParams] = useSearchParams();
  const [source, setSource] = useState<Source>();
  const [error, setError] = useState("");
  const [proseUrl, setProseUrl] = useState("");
  const [check, setCheck] = useState(0);
  useEffect(() => {
    setSource(undefined);
    setError("");
    const controller = new AbortController();
    const options = { signal: controller.signal };
    const draftId = draft.id;
    void Promise.all([
      artifactsClient.getDraftCurrentRevision({ id: draftId }, options),
      artifactsClient.getReleaseReadiness({ draftId }, options),
      artifactsClient.listStudioReturns({ draftId }, options),
    ])
      .then(([{ currentRevision }, state, { results }]) => {
        if (controller.signal.aborted) return;
        const preview = state.preview;
        if (
          !currentRevision ||
          !preview ||
          currentRevision.draftId !== draftId ||
          preview.draftId !== draftId ||
          preview.draftRevisionId !== currentRevision.revisionId ||
          preview.body !== currentRevision.body ||
          results.some(
            (item) =>
              item.draftId !== draftId ||
              item.campaignId !== preview.campaignId ||
              item.projectId !== preview.projectId,
          )
        ) {
          throw new Error(t(labels.stale));
        }
        setSource({ current: currentRevision, state, takes: results });
      })
      .catch((caught) => {
        if (!controller.signal.aborted)
          setError(caught instanceof Error ? caught.message : t(labels.unavailable));
      });
    return () => controller.abort();
  }, [draft.id, check, t]);

  async function openProse() {
    setError("");
    try {
      setProseUrl(await studioURL("prose-studio", "/new", { mode: "import", draftId: draft.id }));
    } catch {
      setError(t(labels.proseUnavailable));
    }
  }

  const preview = source?.state.preview;
  const activeTake = params.get("take");
  const active = activeTake
    ? source?.takes.find((item) => item.id === activeTake)
    : (source?.takes.find((item) => item.candidate?.role === "film") ?? source?.takes[0]);
  const returnTo = "/content?" + params.toString();
  return (
    <article className="mx-auto w-full max-w-6xl min-w-0 space-y-4 px-1 py-2 [overflow-wrap:anywhere] sm:px-6">
      <nav className="flex flex-wrap justify-between gap-2">
        <Button size="sm" variant="secondary" onClick={() => navigate("/content")}>
          {t(labels.back)}
        </Button>
        <Button size="sm" variant="secondary" onClick={() => setCheck((n) => n + 1)}>
          {t(labels.refresh)}
        </Button>
      </nav>
      {error ? (
        <p role="alert" className="text-app-danger">
          {error}
        </p>
      ) : null}
      {source && preview ? (
        <>
          <header className="space-y-2 border-b border-app-border pb-3">
            <p className="text-xs font-semibold uppercase tracking-wide text-app-primary">
              {project} · {source.state.channel} · {source.state.workScope}
            </p>
            <h1
              tabIndex={-1}
              className="max-w-3xl font-serif text-3xl font-medium tracking-tight sm:text-4xl"
            >
              {preview.title || t(labels.compare)}
            </h1>
            <p className="text-sm text-app-muted-foreground">
              {source.state.workScope !== "production" &&
              source.state.approval === "absent" &&
              source.state.execution === "not_requested"
                ? t(labels.private)
                : t(labels.authority, {
                    approval: source.state.approval,
                    execution: source.state.execution.replace(/_/g, " "),
                  })}
            </p>
          </header>
          <div className="grid min-w-0 gap-6 lg:grid-cols-[minmax(0,1.35fr)_minmax(0,1fr)]">
            <section className="min-w-0 space-y-4" aria-label={t(labels.compare)}>
              <TakePicker
                items={source.takes}
                selected={active}
                choose={(id) =>
                  setParams(
                    (previous) => {
                      const next = new URLSearchParams(previous);
                      next.set("take", id);
                      return next;
                    },
                    { preventScrollReset: true },
                  )
                }
              />
              {active ? (
                <TakeComparison
                  key={active.id}
                  take={active}
                  takes={source.takes}
                  current={source.current}
                  state={source.state}
                  onChange={onChange}
                />
              ) : (
                <p role="status">{activeTake ? t(labels.unavailable) : t(labels.noTakes)}</p>
              )}
              {!active && !activeTake
                ? preview.attachments.map((item) => <ExactMedia key={item.id} item={item} />)
                : null}
            </section>
            <section className="min-w-0 space-y-4">
              <h2 className="font-semibold">{t(labels.current)}</h2>
              <p className="whitespace-pre-wrap text-[0.95rem] leading-relaxed">{preview.body}</p>
              <div className="flex flex-wrap items-center gap-2">
                <Button
                  size="sm"
                  variant="secondary"
                  onClick={() =>
                    navigate("/review?" + new URLSearchParams({ draft: draft.id, return: returnTo }))
                  }
                >
                  {t(strings.pages.content.open)}
                </Button>
                {proseUrl ? (
                  <a className="underline" href={proseUrl} target="_blank" rel="noreferrer">
                    {t(labels.proseOpen)}
                  </a>
                ) : (
                  <Button size="sm" variant="secondary" onClick={() => void openProse()}>
                    {t(labels.prose)}
                  </Button>
                )}
              </div>
              <details className="rounded-control border border-app-border p-3 text-sm">
                <summary className="cursor-pointer">
                  {t(labels.readiness)} · {source.state.decision.replace(/_/g, " ")}
                </summary>
                <ul className="my-3 list-disc space-y-2 ps-4">
                  {source.state.reasons.map((reason, index) => (
                    <li key={index}>
                      {reason.action} <span className="text-app-muted-foreground">({reason.owner})</span>
                    </li>
                  ))}
                </ul>
                <p>{preview.sourceWorkId}</p>
                <p>{preview.campaignId}</p>
                <p>
                  {t(labels.current)} · {preview.draftRevisionId}
                </p>
                <p className="font-mono text-xs">{preview.packageDigest}</p>
              </details>
            </section>
          </div>
        </>
      ) : !error ? (
        <p role="status">{t(strings.pages.content.loadingAssets)}</p>
      ) : null}
    </article>
  );
}
