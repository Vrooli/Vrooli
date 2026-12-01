import { useState, type FormEvent } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  ArtworkAction,
  ArtworkAppearance,
  ArtworkKind,
  ArtworkState,
  type ArtworkJob,
  type ArtworkSettings as Settings,
} from "@vrooli/proto-types/nutrition-planner/v1/artwork/artwork_pb";

import {
  activeArtworkKey, artworkImageUrl, artworkSettingsKey, getArtworkSettings,
  quoteArtwork, setArtworkPermission, updateArtwork,
} from "../../api/artwork";
import { listRecipes } from "../../api/recipes";
import { strings } from "../../consts/strings";
import { getCurrentLocale, useTranslation } from "../../i18n";
import "./artworkSettings.css";

type ArtworkKey = (typeof strings.artwork)[keyof typeof strings.artwork];

const jobLabels: Record<ArtworkState, ArtworkKey> = {
  [ArtworkState.UNSPECIFIED]: strings.artwork.stateUnknown,
  [ArtworkState.QUOTED]: strings.artwork.stateQuoted,
  [ArtworkState.QUEUED]: strings.artwork.stateQueued,
  [ArtworkState.SUBMITTING]: strings.artwork.stateSubmitting,
  [ArtworkState.RUNNING]: strings.artwork.stateRunning,
  [ArtworkState.AWAITING_REVIEW]: strings.artwork.stateReview,
  [ArtworkState.APPROVED]: strings.artwork.stateApproved,
  [ArtworkState.AVAILABLE]: strings.artwork.stateAvailable,
  [ArtworkState.REJECTED]: strings.artwork.stateRejected,
  [ArtworkState.FAILED]: strings.artwork.stateFailed,
  [ArtworkState.CANCELED]: strings.artwork.stateCanceled,
  [ArtworkState.CANCEL_PENDING]: strings.artwork.stateCancelPending,
};

type JobAction = { label: ArtworkKey; action: ArtworkAction };

function jobActions(job: ArtworkJob, enabled: boolean): JobAction[] {
  const cancel = { label: strings.artwork.cancel, action: ArtworkAction.CANCEL };
  switch (job.state) {
    case ArtworkState.QUOTED:
      return enabled ? [{ label: strings.artwork.accept, action: ArtworkAction.ACCEPT }, cancel] : [cancel];
    case ArtworkState.QUEUED:
    case ArtworkState.SUBMITTING:
      return enabled ? [{ label: strings.artwork.resume, action: ArtworkAction.CONTINUE }, cancel] : [cancel];
    case ArtworkState.RUNNING:
      return [{ label: strings.artwork.checkResult, action: ArtworkAction.CONTINUE }, cancel];
    case ArtworkState.CANCEL_PENDING:
      return job.imageToolsJobId ? [{ label: strings.artwork.checkCancellation, action: ArtworkAction.CONTINUE }] : [];
    case ArtworkState.AWAITING_REVIEW:
      return [{ label: strings.artwork.approve, action: ArtworkAction.APPROVE }, { label: strings.artwork.reject, action: ArtworkAction.REJECT }];
    case ArtworkState.APPROVED:
      return [{ label: strings.artwork.activate, action: ArtworkAction.ACTIVATE }];
    case ArtworkState.AVAILABLE:
      return [{ label: strings.artwork.deactivate, action: ArtworkAction.DEACTIVATE }];
    default:
      return [];
  }
}

export function ArtworkSettings({ workspaceId }: { workspaceId: string }) {
  const { t } = useTranslation();
  const locale = getCurrentLocale();
  const cache = useQueryClient();
  const key = artworkSettingsKey(workspaceId);
  const settings = useQuery({ queryKey: key, queryFn: () => getArtworkSettings(workspaceId), retry: false });
  const enabled = settings.data?.localGenerationEnabled ?? false;
  const canQuote = enabled && settings.data?.localModelReady;
  const recipes = useQuery({ queryKey: ["artwork-recipes", workspaceId], queryFn: () => listRecipes(workspaceId), enabled: Boolean(canQuote) });
  const [recipeId, setRecipeId] = useState("");
  const [kind, setKind] = useState(ArtworkKind.MEAL);
  const [appearance, setAppearance] = useState(ArtworkAppearance.LIGHT);
  const [summary, setSummary] = useState("");
  const [variation, setVariation] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [focusedJob, setFocusedJob] = useState("");
  const selected = recipes.data?.find((recipe) => recipe.id === recipeId);

  async function perform(action: () => Promise<void>) {
    setBusy(true);
    setError("");
    try {
      await action();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.artwork.actionError));
    } finally {
      setBusy(false);
    }
  }

  function storeJob(job: ArtworkJob) {
    setFocusedJob(job.id);
    cache.setQueryData<Settings>(key, (previous) => previous && ({
      ...previous, jobs: [job, ...previous.jobs.filter((item) => item.id !== job.id)],
    }));
  }

  function requestQuote(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!selected || !summary.trim()) return;
    void perform(async () => {
      const job = await quoteArtwork(workspaceId,
        { recipeId: selected.id, recipeRevision: selected.revision, kind, appearance }, summary, variation);
      storeJob(job);
      setVariation("");
    });
  }

  return <section aria-labelledby="artwork-heading" className="artwork-settings">
    <div className="artwork-heading">
      <div><h2 id="artwork-heading">{t(strings.artwork.title)}</h2>
        <p>{t(strings.artwork.description)}</p>
      </div>
      <button type="button" onClick={() => void settings.refetch()} disabled={settings.isFetching || busy}>{t(strings.artwork.refresh)}</button>
    </div>
    {settings.isPending && <p role="status">{t(strings.artwork.loading)}</p>}
    {settings.isError && <p>{t(strings.artwork.loadError)}</p>}
    {error && <p role="alert" className="artwork-error">{error}</p>}
    {settings.data && <>
      <div className="artwork-policy">
        <div><strong>{enabled ? t(strings.artwork.on) : t(strings.artwork.off)}</strong>
          <p>{settings.data.capabilityDetail}</p>
        </div>
        <button type="button" disabled={busy} onClick={() => void perform(async () => {
          const policy = await setArtworkPermission(workspaceId, !enabled);
          cache.setQueryData(key, policy);
        })}>{enabled ? t(strings.artwork.disable) : t(strings.artwork.enable)}</button>
      </div>
      {canQuote && <form onSubmit={requestQuote} className="artwork-quote" aria-label={t(strings.artwork.quoteForm)}>
        <label>{t(strings.artwork.meal)}<select required value={recipeId} onChange={(event) => setRecipeId(event.target.value)}>
          <option value="">{t(strings.artwork.chooseMeal)}</option>
          {recipes.data?.map((recipe) => <option key={recipe.id} value={recipe.id}>{recipe.name}</option>)}
        </select></label>
        <label>{t(strings.artwork.imageType)}<select value={kind} onChange={(event) => setKind(Number(event.target.value))}>
          <option value={ArtworkKind.MEAL}>{t(strings.artwork.mealPhoto)}</option>
          <option value={ArtworkKind.SCENE}>{t(strings.artwork.todayScene)}</option>
        </select></label>
        <label>{t(strings.artwork.appearance)}<select value={appearance} onChange={(event) => setAppearance(Number(event.target.value))}>
          <option value={ArtworkAppearance.LIGHT}>{t(strings.artwork.light)}</option>
          <option value={ArtworkAppearance.EVENING}>{t(strings.artwork.evening)}</option>
        </select></label>
        <label className="artwork-summary">{t(strings.artwork.visualDescription)}
          <textarea required maxLength={500} rows={3} value={summary} onChange={(event) => setSummary(event.target.value)}
            placeholder={t(strings.artwork.exampleDescription)} />
          <small>{t(strings.artwork.descriptionHint)}</small>
        </label>
        {recipes.isError && <p>{t(strings.artwork.recipeError)}</p>}
        <div className="artwork-request">
          <label><input type="checkbox" checked={Boolean(variation)} onChange={(event) => setVariation(event.target.checked ? crypto.randomUUID() : "")} /> {t(strings.artwork.another)}</label>
          <button className="artwork-primary" disabled={busy || !selected || !summary.trim()} type="submit">{t(strings.artwork.getQuote)}</button>
        </div>
      </form>}
      {settings.data.jobs.length > 0 && <ul className="artwork-jobs" aria-label={t(strings.artwork.jobs)}>
        {settings.data.jobs.map((job) => <li key={job.id}>
          <div className="artwork-job-title">
            <strong>{job.recipeName}</strong>
            <span role={focusedJob === job.id ? "status" : undefined}>{t(jobLabels[job.state])}</span>
          </div>
          <p className="artwork-meta">{t(strings.artwork.metadata, {
            kind: t(job.target?.kind === ArtworkKind.SCENE ? strings.artwork.todayScene : strings.artwork.mealPhoto),
            appearance: t(job.target?.appearance === ArtworkAppearance.EVENING ? strings.artwork.evening : strings.artwork.light),
            revision: job.target?.recipeRevision.toString(), model: job.modelId,
          })}</p>
          {job.state === ArtworkState.QUOTED && <div className="artwork-quote-preview">
            <p>{t(strings.artwork.maximumCharge)} <strong>{new Intl.NumberFormat(locale, { style: "currency", currency: "USD" }).format(job.maximumProviderChargeCents / 100)}</strong> · {t(strings.artwork.expires, { time: new Date(job.quoteExpiresAt).toLocaleTimeString(locale, { hour: "numeric", minute: "2-digit" }) })}</p>
            <p>{job.visualPrompt}</p>
          </div>}
          {job.detail && <p>{job.detail}</p>}
          {job.contentSha256 && [ArtworkState.AWAITING_REVIEW, ArtworkState.APPROVED, ArtworkState.AVAILABLE].includes(job.state) && <figure>
            <img src={artworkImageUrl(workspaceId, job.id)} width={job.width} height={job.height} alt={t(strings.artwork.generatedAlt, { recipe: job.recipeName })} loading="lazy" />
            <figcaption>{job.rightsBasis} · {job.width} × {job.height}</figcaption>
          </figure>}
          <div className="artwork-actions">
            {jobActions(job, enabled).map((item) => <button key={item.action} type="button"
              disabled={busy || (item.action === ArtworkAction.ACCEPT && job.maximumProviderChargeCents !== 0)}
              onClick={() => void perform(async () => {
                const next = await updateArtwork(workspaceId, job.id, item.action);
                storeJob(next);
                if (item.action === ArtworkAction.ACTIVATE || item.action === ArtworkAction.DEACTIVATE) {
                  await Promise.all([cache.invalidateQueries({ queryKey: activeArtworkKey(workspaceId) }), settings.refetch()]);
                }
              })}>{t(item.label)}</button>)}
          </div>
        </li>)}
      </ul>}
    </>}
  </section>;
}
