import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { useSearchParams } from "react-router-dom";
import { buildApiUrl } from "@vrooli/api-base";
import type { AssetReference } from "@vrooli/proto-types/asset-studio/v1/studio/studio_pb";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Input } from "@vrooli/react-component-library/Input/1";

import { API_BASE } from "../../api/client";
import {
  inspectAsset,
  inspectRender,
  judgeConformance,
  releaseAsset,
  selectCandidate,
} from "../../api/studio";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";

const labels = strings.studio;

function CaptionPreview({ url, loaded }: { url: string; loaded(): void }) {
  const { t } = useTranslation();
  const captions = useQuery({
    queryKey: ["captions", url],
    retry: false,
    gcTime: 0,
    refetchOnMount: "always",
    queryFn: async ({ signal }) => {
      const response = await fetch(url, { signal });
      if (!response.ok || !response.headers.get("Content-Type")?.startsWith("text/vtt")) throw new Error();
      const text = await response.text();
      if (!signal.aborted) loaded();
      return text;
    },
  });
  return captions.error ? (
    <p role="alert">{t(labels.missing)}</p>
  ) : (
    <pre className="max-h-[55vh] overflow-auto whitespace-pre-wrap">{captions.data}</pre>
  );
}

function ReleaseReview({
  asset,
  identityID,
  refresh,
}: {
  asset: AssetReference;
  identityID?: string;
  refresh(): void;
}) {
  const { t } = useTranslation();
  const [rights, setRights] = useState("");
  const [checked, setChecked] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState(false);
  const [ready, setReady] = useState(false);
  const [failed, setFailed] = useState(false);
  const [released, setReleased] = useState<AssetReference>();
  const url = buildApiUrl(
    "/api/v1/assets/" + encodeURIComponent(asset.id) + "/content?preview_sha256=" + asset.contentSha256,
    { baseUrl: API_BASE },
  );
  const shown = released ?? asset;
  const canRelease =
    ready && !busy && !failed && !error && checked && /^[A-Za-z0-9_.:@-]{1,256}$/.test(rights.trim());
  const external = asset.derivationOperation.startsWith("external-ingest:");
  async function confirm() {
    if (!canRelease) return;
    setBusy(true);
    try {
      if (identityID) await judgeConformance(asset.id, identityID);
      setReleased(await releaseAsset(asset, rights.trim()));
    } catch {
      setError(true);
    } finally {
      setBusy(false);
    }
  }
  return (
    <article className="mx-auto max-w-4xl space-y-4 [overflow-wrap:anywhere]">
      <header>
        <p className="text-xs uppercase tracking-wider text-app-muted-foreground">
          {shown.status === "in_review" ? t(labels.review) : shown.status}
        </p>
        <h2 className="mt-2 text-2xl font-semibold">{asset.altText}</h2>
        <p className="text-sm">
          {asset.producingScenario} · {asset.producerVersion}
        </p>
      </header>
      {failed ? (
        <p role="alert">{t(labels.missing)}</p>
      ) : asset.mediaType.startsWith("image/") ? (
        <img
          src={url}
          onLoad={() => setReady(true)}
          alt={asset.altText}
          className="mx-auto max-h-[55vh] max-w-full object-contain"
          onError={() => setFailed(true)}
        />
      ) : asset.mediaType.startsWith("video/") ? (
        <video
          controls
          playsInline
          onLoadedMetadata={() => setReady(true)}
          preload="metadata"
          src={url}
          aria-label={asset.altText}
          className="mx-auto max-h-[55vh] max-w-full"
          onError={() => setFailed(true)}
        />
      ) : asset.mediaType === "text/vtt" ? (
        <CaptionPreview url={url} loaded={() => setReady(true)} />
      ) : null}
      <p className="text-sm">
        {asset.mediaType} · {asset.width ? asset.width + " × " + asset.height + " · " : ""}
        {asset.byteLength.toString()} B
      </p>
      <p className="whitespace-pre-wrap text-sm">{asset.disclosure}</p>
      <p className="font-mono text-xs">SHA-256 · {asset.contentSha256}</p>
      {shown.releaseVersion ? (
        <p role="status">
          {t(labels.released, { id: shown.id })} · {shown.releaseVersion} · {shown.rightsRef}
        </p>
      ) : shown.status === "in_review" && (external || identityID) ? (
        <fieldset disabled={busy || error} className="space-y-3 border-t border-app-border pt-4">
          <p className="text-sm">{t(labels.scope)}</p>
          {identityID ? <p className="text-sm">{t(labels.basis)}</p> : null}
          <label className="block text-sm">
            {t(labels.rightsRef)}
            <Input
              value={rights}
              onChange={(e) => {
                setRights(e.target.value);
                setChecked(false);
              }}
            />
          </label>
          <label className="flex items-center gap-2 text-sm">
            <input type="checkbox" checked={checked} onChange={(event) => setChecked(event.target.checked)} />
            {t(labels.checked)}
          </label>
          <Button disabled={!canRelease} onClick={() => void confirm()}>
            {t(identityID ? labels.release : labels.rights)}
          </Button>
        </fieldset>
      ) : null}
      {error ? <p role="alert">{t(labels.releaseError)}</p> : null}
      <Button variant="secondary" disabled={busy} onClick={refresh}>
        {t(labels.recheck)}
      </Button>
    </article>
  );
}

function Candidate({
  id,
  digest,
  identityID,
  refresh,
}: {
  id: string;
  digest?: string;
  identityID?: string;
  refresh(): void;
}) {
  const { t } = useTranslation();
  const read = useQuery({
    queryKey: ["asset", id, digest],
    retry: false,
    gcTime: 0,
    refetchOnMount: "always",
    queryFn: () => inspectAsset(id),
    refetchOnWindowFocus: false,
  });
  if (read.isFetching) return <p role="status">{t(labels.inspect)}</p>;
  if (read.error || !read.data || (digest && read.data.contentSha256 !== digest))
    return <p role="alert">{t(labels.missing)}</p>;
  return <ReleaseReview asset={read.data} identityID={identityID} refresh={refresh} />;
}

function RenderInspection({ id, refresh }: { id: string; refresh(): void }) {
  const { t } = useTranslation();
  const receipt = useQuery({
    queryKey: ["render", id],
    retry: false,
    gcTime: 0,
    refetchOnMount: "always",
    queryFn: () => inspectRender(id),
    refetchOnWindowFocus: false,
  });
  const [selected, setSelected] = useState<AssetReference>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState(false);
  async function choose(assetId: string) {
    setBusy(true);
    setError(false);
    try {
      setSelected(await selectCandidate(assetId));
    } catch {
      setError(true);
    } finally {
      setBusy(false);
    }
  }
  const job = receipt.data;
  if (receipt.isFetching) return <p role="status">{t(labels.processing)}</p>;
  if (!job || receipt.error) return <p role="alert">{t(labels.missing)}</p>;
  const identityID =
    job.provenance?.identityVersionIds.length === 1 ? job.provenance.identityVersionIds[0] : undefined;
  const active =
    selected ?? job.candidates.find((item) => item.status === "in_review" || item.status === "released");
  if (active)
    return (
      <Candidate id={active.id} digest={active.contentSha256} identityID={identityID} refresh={refresh} />
    );
  return (
    <section className="space-y-3 [overflow-wrap:anywhere]">
      <h2 className="text-2xl font-semibold">
        {t(labels.processing)} · {job.status}
      </h2>
      <p>{job.id}</p>
      <p>
        {job.provenance?.model} ·{" "}
        {job.actualCostRecorded ? t(labels.recordedCost) + " $" + job.actualCost : t(labels.unknownCost)}
      </p>
      {job.failureCode ? <p role="alert">{job.failureCode}</p> : null}
      {job.status === "succeeded"
        ? job.candidates.map((asset) => (
            <Button key={asset.id} disabled={busy} onClick={() => void choose(asset.id)}>
              {t(labels.candidate, { id: asset.id.slice(0, 8) })}
            </Button>
          ))
        : null}
      {error ? <p role="alert">{t(labels.selectError)}</p> : null}
      <Button variant="secondary" disabled={busy} onClick={refresh}>
        {t(labels.recheck)}
      </Button>
    </section>
  );
}

export function AssetInspection() {
  const [params] = useSearchParams();
  const { t } = useTranslation();
  const [attempt, setAttempt] = useState(0);
  const render = params.get("render");
  const id = params.get("asset");
  const digest = params.get("sha256");
  const refresh = () => setAttempt((n) => n + 1);
  return (
    <div key={params.toString() + ":" + attempt}>
      {render && !id && !digest ? (
        <RenderInspection id={render} refresh={refresh} />
      ) : !render && id && digest && /^[0-9a-f]{64}$/.test(digest) ? (
        <Candidate id={id} digest={digest} refresh={refresh} />
      ) : (
        <p role="alert">{t(labels.missing)}</p>
      )}
    </div>
  );
}
