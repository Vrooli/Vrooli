import { speakerMessage } from "./speakerWarnings";
import { useEffect, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Textarea } from "@vrooli/react-component-library/Textarea/1";
import { useToastActions } from "@vrooli/react-component-library/ToastManager/1";
import { Panel } from "../../components/ui/panel";
import { useTranslation } from "../../i18n";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { getRouteEvidence } from "../../services/sttEngines";
import { TagInput } from "./TagInput";
import { corpusExport, corpusKey, currentClip, listClips, type Clip } from "./clipStore";
import { localReplay } from "./localReplay";

const labels = strings.dictationStudio;
const ids = selectors.dictationStudio;

function Playback({ clip }: { clip: Clip }) {
  const { t } = useTranslation();
  const [url, setUrl] = useState("");
  useEffect(() => {
    const next = URL.createObjectURL(clip.wav);
    setUrl(next);
    return () => URL.revokeObjectURL(next);
  }, [clip.wav]);
  const end = new Date(clip.durationMs).toISOString().slice(11, 23);
  const caption = "WEBVTT\n\n00:00:00.000 --> " + end + "\n" + clip.referenceText.replace(/-->/g, "—>");
  return url ? (
    <audio data-testid={ids.reviewAudio} className="w-full" controls preload="metadata" src={url}>
      <track kind="captions" srcLang="en" label={t(labels.transcriptCaptionTrackLabel)}
        src={`data:text/vtt;charset=utf-8,${encodeURIComponent(caption)}`} />
    </audio>
  ) : null;
}

function EditClip({ clip, onCompare }: { clip: Clip; onCompare: () => void }) {
  const { t } = useTranslation();
  const { push } = useToastActions();
  const query = useQueryClient();
  const [referenceText, setReferenceText] = useState(clip.referenceText);
  const [tags, setTags] = useState(clip.tags);
  const [confirm, setConfirm] = useState(false);
  const changed = referenceText.trim() !== clip.referenceText || tags.length !== clip.tags.length || tags.some((t, i) => t !== clip.tags[i]);
  const mutation = useMutation({
    mutationFn: (remove: boolean) => currentClip(clip, remove ? "delete" : { referenceText, tags }),
    gcTime: 0,
    onSuccess: async (_, remove) => {
      await query.invalidateQueries({ queryKey: corpusKey });
      push({ title: t(remove ? labels.clipDeleted : labels.saveSuccess) });
    },
  });
  return <>
    <label className="text-sm font-medium">
      {t(labels.referenceLabel)}
      <Textarea aria-label={t(labels.referenceLabel)} className="mt-1" value={referenceText} rows={4} disabled={mutation.isPending}
        onChange={e => setReferenceText(e.currentTarget.value)} />
    </label>
    <TagInput tags={tags} onChange={setTags} />
    <div className="flex flex-wrap gap-2">
      <Button disabled={!changed || !referenceText.trim() || mutation.isPending}
        onClick={() => mutation.mutate(false)}>{t(labels.saveChanges)}</Button>
      <Button disabled={changed || mutation.isPending} variant="secondary" onClick={onCompare}>{t(labels.compareLocal)}</Button>
      {!confirm && <Button variant="ghost" disabled={mutation.isPending} data-testid={ids.clipDelete({ id: clip.id })}
        onClick={() => setConfirm(true)}>{t(labels.deleteClip)}</Button>}
    </div>
    {confirm && <div role="group" className="flex flex-wrap gap-2">
      <Button variant="secondary" disabled={mutation.isPending} onClick={() => mutation.mutate(true)}>{t(labels.confirmDelete)}</Button>
      <Button variant="ghost" onClick={() => setConfirm(false)}>{t(labels.cancel)}</Button>
    </div>}
    {mutation.isError && <p role="alert">{t(labels.storageError)}</p>}
  </>;
}

function RouteEvidence() {
  const { t } = useTranslation();
  const evidence = useQuery({ queryKey: ["dictation", "route-evidence"], queryFn: getRouteEvidence, retry: false });
  const route = evidence.data;
  return <Panel title={t(labels.routeTitle)} description={t(labels.routeHint)}
    actions={<Button variant="secondary" size="sm" disabled={evidence.isFetching}
      onClick={() => void evidence.refetch()}>{t(labels.refresh)}</Button>}>
    {evidence.isError ? <p role="alert">{t(labels.routeUnavailable)}</p> : route ? (
      <div className="space-y-1 break-words text-sm" data-testid={ids.routeEvidence}>
        <strong>{route.routeId || t(labels.routeUnavailable)}</strong>
        <span> · {route.platform} · {route.condition}</span>
        {(route.degraded || route.fallback) && <p role="status">{t(labels.routeFallback)}</p>}
        <p>{t(labels.eligibleRoutes)} · {route.eligibleRouteIds.join(", ") || "—"}</p>
        <details className="text-xs text-app-muted-foreground">
          <summary>{t(labels.routePolicy)}</summary>
          <code className="break-all">{route.ruleSha256}</code>
        </details>
      </div>
    ) : <p role="status">{t(labels.routeLoading)}</p>}
  </Panel>;
}

function CompareClip({ clip }: { clip: Clip }) {
  const { t } = useTranslation();
  const active = useRef<AbortController | undefined>(undefined);
  const [pending, setPending] = useState(false);
  const [failure, setFailure] = useState("");
  const [result, setResult] = useState<{ text: string; model: string; elapsed: number }>();
  useEffect(() => () => active.current?.abort(), []);
  const run = async () => {
    if (active.current && !active.current.signal.aborted) return;
    const controller = new AbortController();
    active.current = controller;
    setPending(true);
    setResult(undefined);
    setFailure("");
    try {
      const start = performance.now();
      const response = await localReplay(async () => (await currentClip(clip)).wav, controller.signal);
      if (controller.signal.aborted) return;
      if (response.rejected) setFailure(t(speakerMessage("excluded", response.cause)));
      else if (response.unverified) setFailure(t(response.cause === "separation_unavailable"
        ? labels.replayNotIsolated : response.cause ? speakerMessage("excluded", response.cause) : labels.replayUnverified));
      else setResult({ ...response, elapsed: Math.round(performance.now() - start) });
    } catch {
      if (!controller.signal.aborted) setFailure(t(labels.replayError));
    } finally {
      if (active.current === controller) active.current = undefined;
      if (!controller.signal.aborted) setPending(false);
    }
  };
  return <>
    <div className="text-sm"><strong>{t(labels.referenceLabel)}</strong><p>{clip.referenceText}</p></div>
    <p className="text-xs text-app-muted-foreground">{t(labels.replayHint)}</p>
    {pending ? <Button variant="secondary" onClick={() => { active.current?.abort(); setPending(false); }}>
      {t(labels.cancel)}
    </Button> : <Button data-testid={ids.startExperiment} onClick={() => void run()}>{t(labels.startExperiment)}</Button>}
    {failure && <p role="alert">{failure}</p>}
    <div data-testid={ids.compareResults} className="grid gap-3 text-sm sm:grid-cols-2" aria-live="polite">
      {[
        { label: t(labels.originalTranscript), text: clip.transcript },
        ...(result ? [{ label: `${result.model} · ${result.elapsed} ms`, text: result.text }] : []),
      ].map(({ label, text }) => <div key={label}>
        <h3 className="font-medium">{label}</h3>
        <p className="my-1 whitespace-pre-wrap">{text || "—"}</p>
        {text && <p className="text-xs">{t(text === clip.referenceText ? labels.exactMatch : labels.differs)}</p>}
      </div>)}
    </div>
  </>;
}

export function LocalCorpus({ lab, onCompare, id, select }: { lab: boolean; onCompare: () => void; id: string; select: (id: string) => void }) {
  const { t, i18n } = useTranslation();
  const seconds = new Intl.NumberFormat(i18n.language, { style: "unit", unit: "second", maximumFractionDigits: 1 });
  const clips = useQuery({ queryKey: corpusKey, queryFn: listClips, retry: false, gcTime: 0 });
  const selected = clips.data?.find(clip => clip.id === id) ?? clips.data?.[0];
  const download = useMutation({
    gcTime: 0,
    mutationFn: async () => {
      const rows = await listClips();
      const displayed = clips.data;
      if (!displayed || rows.length !== displayed.length ||
          rows.some((row, i) => row.id !== displayed[i]?.id || row.revision !== displayed[i].revision)) {
        throw new Error("Corpus changed");
      }
      const link = document.createElement("a");
      link.href = URL.createObjectURL(await corpusExport(rows));
      link.download = "pan-corpus.json";
      link.click();
      setTimeout(() => URL.revokeObjectURL(link.href), 1000);
    },
  });
  return <div className="flex min-w-0 flex-col gap-4">
    {lab && <RouteEvidence />}
    <Panel title={t(lab ? labels.compareLocal : labels.corpusTitle)} description={t(labels.localNotice)}
      actions={<Button variant="ghost" size="sm" disabled={clips.isFetching}
        onClick={() => void clips.refetch()}>{t(labels.refresh)}</Button>}>
      {clips.isError ? <p role="alert">{t(labels.corpusError)}</p> : clips.isPending ?
        <p role="status">{t(labels.clipPickerLoading)}</p> : !selected ? (
          <p className="text-sm" data-testid={ids.corpusList}>{t(labels.corpusEmpty)}</p>
        ) : <div className="grid min-w-0 gap-4 md:grid-cols-[minmax(0,2fr)_minmax(0,3fr)]">
          <div className="min-w-0 space-y-3">
            <select className="w-full min-w-0 rounded-control border border-app-border bg-app-surface p-2 md:hidden"
              aria-label={t(labels.corpusTitle)} value={selected.id} onChange={e => select(e.target.value)}>
              {clips.data.map(clip => <option key={clip.id} value={clip.id}>{clip.referenceText}</option>)}
            </select>
            <ul data-testid={ids.corpusList} className="hidden max-h-96 overflow-y-auto md:block">
              {clips.data.map(clip => <li key={clip.id} data-testid={ids.clipRow({ id: clip.id })}>
                <button type="button" aria-pressed={clip.id === selected.id} onClick={() => select(clip.id)}
                  className="w-full break-words rounded-control p-3 text-start text-sm hover:bg-app-surface-muted aria-pressed:bg-app-surface-muted">
                  <span className="line-clamp-2">{clip.referenceText}</span>
                  <span className="text-xs text-app-muted-foreground">
                    {seconds.format(clip.durationMs / 1000)} · {t(clip.source === "scripted" ? labels.sourceScripted : labels.sourceFreeForm)}
                    {clip.tags.length ? ` · ${clip.tags.join(", ")}` : ""}
                  </span>
                </button>
              </li>)}
            </ul>
            {!lab && <div className="space-y-1">
              <Button variant="secondary" disabled={download.isPending} onClick={() => download.mutate()}>
                {t(labels.exportCorpus, { count: clips.data.length })}
              </Button>
              <p className="text-xs text-app-muted-foreground">{t(labels.exportHint)}</p>
              {download.isError && <p role="alert">{t(labels.storageError)}</p>}
            </div>}
          </div>
          <section key={`${selected.id}-${selected.revision}`} className="flex min-w-0 flex-col gap-3 break-words">
            <Playback clip={selected} />
            {lab ? <CompareClip clip={selected} /> : <EditClip clip={selected} onCompare={onCompare} />}
          </section>
        </div>}
    </Panel>
  </div>;
}
