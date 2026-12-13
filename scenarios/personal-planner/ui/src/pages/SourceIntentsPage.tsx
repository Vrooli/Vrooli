import { useRef, useState, type FormEvent } from "react";
import { Link, useLocation, useNavigate, useSearchParams } from "react-router-dom";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, CalendarCheck } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { FormField } from "@vrooli/react-component-library/FormField/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Textarea } from "@vrooli/react-component-library/Textarea/1";

import { ApiError } from "../api/client";
import {
  agentManagerSource, agentWorkSource, applySourcePlacement, contentDeskSource, getSourceCapabilities, getSourceIntent, getSourceIntents, nutritionPlannerSource,
  previewSourcePlacement, releaseSourcePlacement, setSourcePlannerEstimate, submitContentDeskIntent, submitSourceIntent,
  type SourceCapability, type SourceIntent, type SourceIntentEntry, type SourcePlacement, type SourcePreview,
} from "../api/sourceIntake";
import { AdaptivePageHeader } from "../components/AdaptivePageHeader";
import { ObservatoryScene } from "../components/ObservatoryScene";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { formatDate, formatNumber } from "../i18n/format";
import "./source-intents.css";

const copy = strings.sourceIntake;
const queryKey = (source: string) => ["source-intents", source];
const agentReviewCommand = "agent-manager task planner-review <id> --minutes 30 --timezone UTC --include-completion";

function makeCommandKey() {
  return `source:${crypto.getRandomValues(new Uint32Array(4)).join("-")}`;
}

function jsonObject(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function wasRejected(error: unknown): error is ApiError {
  return error instanceof ApiError && error.status >= 400 && error.status < 500;
}

function requestError(error: unknown, fallback: string) {
  return wasRejected(error) ? error.message.replace(/^[^:]+: /, "") : fallback;
}

function dateTime(value: string, timeZone?: string) {
  return formatDate(new Date(value), { dateStyle: "medium", timeStyle: "short", timeZone });
}

function intentLink(source: string, id?: string) {
  const params = new URLSearchParams({ source });
  if (id) params.set("intent", id);
  return `/plan/source-intents?${params}`;
}

function SourceScheduleFacts({ intent }: { intent: SourceIntent }) {
  const { t } = useTranslation();
  const { timing, constraints } = intent;
  return <>
    {(constraints || timing) && <dl className="source-intent-pins">
      {constraints && <>
        <div><dt>{t(copy.observedAt)}</dt><dd><time dateTime={constraints.validatedAt}>{dateTime(constraints.validatedAt, timing?.zone)}</time></dd></div>
        <div><dt>{t(copy.validUntil)}</dt><dd><time dateTime={constraints.validUntil}>{dateTime(constraints.validUntil, timing?.zone)}</time></dd></div>
      </>}
      {timing?.zone && <div><dt>{t(copy.timeZone)}</dt><dd>{timing.zone}</dd></div>}
      {timing?.wantedByDate && <div><dt>{t(copy.wantedBy)}</dt><dd>{formatDate(new Date(`${timing.wantedByDate}T00:00:00Z`), { dateStyle: "medium", timeZone: "UTC" })}</dd></div>}
    </dl>}
    {timing?.eligibleWindows && timing.eligibleWindows.length > 0 && <div className="source-intent-windows">
      <strong>{t(copy.eligibleWindows)}</strong>
      <ul>{timing.eligibleWindows.map(({ start, end }, index) => <li key={`${start}:${end}:${index}`}>
        <time dateTime={start}>{dateTime(start, timing.zone)}</time> – <time dateTime={end}>{dateTime(end, timing.zone)}</time>
      </li>)}</ul>
    </div>}
  </>;
}

function SourceRevisionDetails({ entry }: { entry: SourceIntentEntry }) {
  const { t } = useTranslation();
  const { source, constraints } = entry.intent;
  const { reservation } = entry;
  return <details className="source-intent-revisions">
    <summary>{t(copy.revisionDetails)}</summary>
    <dl className="source-intent-pins">
      <div><dt>{t(copy.sourceRevision)}</dt><dd>{source.appId} / {source.objectType} / {source.objectId}</dd></div>
      <div><dt>{t(copy.sourceItemRevision)}</dt><dd>{source.sourceItemRevision ?? source.sequence}</dd></div>
      <div><dt>{t(copy.sourceRevisionId)}</dt><dd>{source.sourceRevision}</dd></div>
      <div><dt>{t(copy.plannerWorkItem)}</dt><dd>{entry.workItemId}</dd></div>
      {entry.allocationId && <div><dt>{t(copy.plannerAllocation)}</dt><dd>{entry.allocationId} · r{entry.allocationRevision}</dd></div>}
      {constraints && <div><dt>{t(copy.constraintVersion)}</dt><dd>{constraints.version}</dd></div>}
      {entry.appliedSequence !== undefined && entry.appliedSequence > 0 &&
        <div><dt>{t(copy.acceptedSequence)}</dt><dd>{formatNumber(entry.appliedSequence)}</dd></div>}
    </dl>
    {reservation && <p>{t(copy.reservedPins, { revision: reservation.sourceRevision, constraints: reservation.constraintVersion })}</p>}
  </details>;
}

function SlotDetails({ slot }: { slot: SourcePlacement & { durationMinutes: number } }) {
  const { t } = useTranslation();
  return <p>{t(copy.previewSlot, {
    date: formatDate(new Date(`${slot.localDate}T00:00:00Z`), { dateStyle: "medium", timeZone: "UTC" }),
    time: formatDate(slot.startMinutes * 60_000, { timeStyle: "short", timeZone: "UTC" }),
    minutes: formatNumber(slot.durationMinutes),
  })}</p>;
}

function IntentReview({ entry, capability }: { entry: SourceIntentEntry; capability: SourceCapability }) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [date, setDate] = useState(entry.intent.timing?.preferredLocalDate ?? "");
  const [time, setTime] = useState("");
  const [estimate, setEstimate] = useState("");
  const [proposal, setProposal] = useState<{ slot: SourcePreview; commandKey: string }>();
  const releaseKey = useRef<string>();
  const refreshIntents = () => queryClient.invalidateQueries({ queryKey: queryKey(capability.id) });
  const plannerEstimate = useMutation({
    mutationFn: (minutes: number) => setSourcePlannerEstimate(entry.id, minutes, makeCommandKey()),
    onSuccess: async () => { setEstimate(""); await refreshIntents(); },
    onError: refreshIntents,
  });
  const preview = useMutation({
    mutationFn: (slot: SourcePlacement) => previewSourcePlacement(entry.id, slot),
    onSuccess: (slot) => setProposal({ slot, commandKey: makeCommandKey() }),
    onError: refreshIntents,
  });
  const change = useMutation({
    mutationFn: (command: { slot: SourcePreview; commandKey: string } | { revision: number; commandKey: string }) =>
      "slot" in command
        ? applySourcePlacement(entry.id, command.slot, command.commandKey)
        : releaseSourcePlacement(entry.id, command.revision, command.commandKey),
    onSuccess: async () => {
      setProposal(undefined);
      releaseKey.current = undefined;
      await Promise.all([
        refreshIntents(),
        ...["today-allocations", "calendar-range", "work-items", "forecast"].map((key) =>
          queryClient.invalidateQueries({ queryKey: [key] })),
      ]);
    },
    onError: (error) => {
      if (wasRejected(error)) {
        setProposal(undefined);
        releaseKey.current = undefined;
      }
      return refreshIntents();
    },
  });

  const busy = preview.isPending || change.isPending || plannerEstimate.isPending;
  const sourceRemaining = entry.intent.effort?.remaining.centralMinutes;
  const plannerMinutes = capability.id === contentDeskSource ? entry.intent.plannerEstimateMinutes : undefined;
  const remaining = sourceRemaining ?? plannerMinutes;
  const reservation = entry.reservation;
  const marker = entry.intent.kind === "marker";
  const mealPrep = capability.id === nutritionPlannerSource;
  const completed = entry.intent.outcome === "completed";
  const workAction = capability.id === contentDeskSource ? "reserve_work" : mealPrep ? "reserve_prep" : "reserve_review";
  const canPreview = capability.allowedActions.includes("preview") && capability.allowedActions.includes("accept") &&
    !entry.allocationId && (entry.state === "pending" || entry.state === "ready") && remaining != null &&
    entry.intent.constraints?.allowedActions?.includes(workAction);
  const releasableRevision = entry.allocationId && capability.allowedActions.includes("release") ? entry.allocationRevision : undefined;
  const slotLocked = busy || Boolean(proposal && change.isError && !wasRejected(change.error));
  const failure = change.error ?? preview.error;

  const resetPreview = () => {
    setProposal(undefined);
    preview.reset();
    change.reset();
  };

  const checkSlot = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!canPreview || slotLocked || !date || !time) return;
    const hours = Number(time.slice(0, 2));
    const minutes = Number(time.slice(3, 5));
    resetPreview();
    preview.mutate({ localDate: date, startMinutes: hours * 60 + minutes });
  };

  return <div className="source-intent-review">
    {marker && <p>{t(copy.markerDetail)}</p>}
    {completed && <p>{t(entry.allocationId ? copy.completedReservation : copy.completedDetail)}</p>}
    {entry.intent.removed && !completed && <p>{mealPrep
      ? t(entry.allocationId ? copy.noochRemovedReservation : copy.noochRemovedDetail)
      : t(entry.allocationId ? copy.canceledReservation : copy.canceled)}</p>}
    {!entry.intent.removed && entry.state === "needs_review" && <p>{t(copy.changedReservation)}</p>}
    {entry.state === "stale" && <p>{t(copy.staleDetail)}</p>}
    {entry.intent.kind === "human_work" && <p>{remaining == null
      ? t(mealPrep ? copy.noochUnknown : copy.unknownEffort)
      : t(plannerMinutes != null ? copy.plannerMinutes : mealPrep ? copy.noochMinutes : copy.reviewMinutes, { minutes: formatNumber(remaining) })}</p>}
    {capability.id === contentDeskSource && sourceRemaining == null && plannerMinutes == null && entry.state === "pending" &&
      <form className="source-intent-slot" onSubmit={(event) => { event.preventDefault(); const value = Number(estimate); if (Number.isInteger(value) && value > 0 && value <= 480) plannerEstimate.mutate(value); }}>
        <FormField required label={t(copy.plannerEstimate)} control={<Input type="number" min="1" max="480" step="1" aria-label={t(copy.plannerEstimate)} required value={estimate} disabled={busy} onChange={(event) => setEstimate(event.target.value)} />} />
        <Button type="submit" variant="secondary" pending={plannerEstimate.isPending} disabled={busy || !estimate}>{t(copy.recordPlannerEstimate)}</Button>
      </form>}
    <SourceScheduleFacts intent={entry.intent} />
    {reservation && <div className="source-intent-proposal">
      <div>
        <strong>{t(copy.reserved)}{reservation.timezone ? ` · ${reservation.timezone}` : ""}</strong>
        <SlotDetails slot={reservation} />
      </div>
    </div>}
    {canPreview && <form className="source-intent-slot" onSubmit={checkSlot}>
      <FormField required label={t(mealPrep ? copy.noochDate : copy.date)} control={<Input type="date" aria-label={t(mealPrep ? copy.noochDate : copy.date)} required value={date} max={mealPrep ? entry.intent.timing?.preferredLocalDate : undefined} disabled={slotLocked} onChange={(event) => { setDate(event.target.value); resetPreview(); }} />} />
      <FormField required label={t(copy.time)} control={<Input type="time" aria-label={t(copy.time)} required value={time} disabled={slotLocked} onChange={(event) => { setTime(event.target.value); resetPreview(); }} />} />
      <Button type="submit" variant="secondary" pending={preview.isPending} disabled={slotLocked || !date || !time}>{t(copy.preview)}</Button>
    </form>}
    {canPreview && proposal && <div className="source-intent-proposal">
      <div role="status">
        <strong>{t(copy.proposed)}</strong>
        <SlotDetails slot={proposal.slot} />
      </div>
      <Button type="button" pending={change.isPending} disabled={busy} onClick={() => change.mutate(proposal)}>{t(copy.accept)}</Button>
    </div>}
    {releasableRevision !== undefined && <Button type="button" variant="secondary" pending={change.isPending} disabled={busy} onClick={() => {
      releaseKey.current ??= makeCommandKey();
      change.mutate({ revision: releasableRevision, commandKey: releaseKey.current });
    }}>{t(copy.release)}</Button>}
    {failure && <p role="alert">{requestError(failure, t(change.error ? copy.uncertain : copy.previewError))}</p>}
    {plannerEstimate.error && <p role="alert">{requestError(plannerEstimate.error, t(copy.uncertain))}</p>}
    <SourceRevisionDetails entry={entry} />
  </div>;
}

function IntentDelivery({ source, selected, handoff }: { source: string; selected?: SourceIntentEntry; handoff: string }) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const [draft, setDraft] = useState(handoff);
  const [parseError, setParseError] = useState("");
  const commandKey = useRef<string>();
  const fixture = source === agentWorkSource;
  const mealPrep = source === nutritionPlannerSource;
  const contentDesk = source === contentDeskSource;
  const delivery = useMutation({
    mutationFn: ({ intent, key }: { intent: unknown; key: string }) => contentDesk
      ? submitContentDeskIntent(intent, key)
      : submitSourceIntent(intent, key),
    onSuccess: async (result) => {
      commandKey.current = undefined;
      setDraft("");
      await queryClient.invalidateQueries({ queryKey: queryKey(source) });
      if (mealPrep || contentDesk) await navigate(intentLink(source, result.id), { replace: true });
    },
  });

  const updateDraft = (value: string) => {
    setDraft(value);
    setParseError("");
    commandKey.current = undefined;
    delivery.reset();
  };

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (delivery.isPending) return;
    let input: unknown;
    try {
      input = JSON.parse(draft);
    } catch {
      setParseError(t(copy.invalidJson));
      return;
    }
    const envelope = jsonObject(input) ? input : undefined;
    const intent = fixture || contentDesk ? envelope : envelope?.intent;
    if (!jsonObject(intent) || (!contentDesk && (!jsonObject(intent.source) || intent.source.appId !== source))) {
      setParseError(t(copy.wrongSource));
      return;
    }
    if (fixture || contentDesk) {
      commandKey.current ??= makeCommandKey();
    } else if (typeof envelope?.idempotencyKey === "string" && envelope.idempotencyKey) {
      commandKey.current = envelope.idempotencyKey;
    } else {
      setParseError(t(mealPrep ? copy.noochExportMissingKey : copy.agentExportMissingKey));
      return;
    }
    delivery.mutate({ intent, key: commandKey.current });
  };

  return <details className="source-intent-delivery" open={Boolean(handoff) || undefined}>
    <summary>{t(mealPrep ? copy.noochImportTitle : contentDesk ? copy.contentDeskImportTitle : fixture ? copy.importTitle : copy.agentImportTitle)}</summary>
    <form onSubmit={submit}>
      {mealPrep ? <p>{t(copy.noochImportHelp)}</p> : contentDesk ? <p>{t(copy.contentDeskImportHelp)}</p> : fixture ? <p>{t(copy.importHelp)}</p> : <>
        <p>{t(copy.agentImportHelp)}</p>
        <p><code>{agentReviewCommand}</code></p>
      </>}
      <FormField label={t(copy.jsonLabel)} required control={<Textarea aria-label={t(copy.jsonLabel)} required dir="ltr" spellCheck={false} rows={6} value={draft} disabled={delivery.isPending} onChange={(event) => updateDraft(event.target.value)} />} />
      <div className="source-intent-actions">
        <Button type="submit" pending={delivery.isPending} disabled={delivery.isPending || !draft.trim()}>{t(copy.importAction)}</Button>
        {fixture && selected && <Button type="button" variant="secondary" disabled={delivery.isPending} onClick={() => updateDraft(JSON.stringify(selected.intent, null, 2))}>{t(copy.loadSelected)}</Button>}
      </div>
      {delivery.isSuccess && <p role="status">{t(copy.recorded)}</p>}
      {(parseError || delivery.error) && <p role="alert">{parseError || requestError(delivery.error, t(copy.uncertain))}</p>}
    </form>
  </details>;
}

export function SourceIntentsPage() {
  const { t } = useTranslation();
  const [params] = useSearchParams();
  const { hash } = useLocation();
  const source = params.get("source") ?? agentWorkSource;
  const draft = source === nutritionPlannerSource ? new URLSearchParams(hash.slice(1)).get("source-intent") ?? "" : "";
  const handoff = draft.length <= 16_384 ? draft : "";
  const intentId = params.get("intent");
  const capabilities = useQuery({ queryKey: ["source-intake-capabilities"], queryFn: ({ signal }) => getSourceCapabilities(signal) });
  const capability = capabilities.data?.find(({ id }) => id === source);
  const intents = useQuery({ queryKey: queryKey(source), queryFn: ({ signal }) => getSourceIntents(source, signal), enabled: Boolean(capability) });
  const entries = intents.data ?? [];
  const recentSelection = entries.find(({ id }) => id === intentId);
  const exactIntent = useQuery({
    queryKey: [...queryKey(source), intentId],
    queryFn: ({ signal }) => getSourceIntent(source, intentId ?? "", signal),
    enabled: Boolean(intentId) && intents.isSuccess && !recentSelection,
    retry: false,
  });
  const selected = recentSelection ?? exactIntent.data;
  const orderedEntries = selected ? [selected, ...entries.filter(({ id }) => id !== selected.id)] : entries;

  return <ObservatoryScene kind="plan"><section className="planner-surface source-intents-page" aria-labelledby="source-intents-heading">
    <div className="source-intent-actions"><Link className="source-intent-link" to="/plan"><ArrowLeft size={16} aria-hidden="true" />{t(copy.back)}</Link></div>
    <AdaptivePageHeader className="planner-page-header" headingId="source-intents-heading" eyebrow={t(copy.eyebrow)}
      title={source === nutritionPlannerSource && capability ? t(copy.nooch) : capability?.id === contentDeskSource ? t(copy.contentDesk) : capability?.id === agentWorkSource ? t(copy.fixture) : capability?.id === agentManagerSource ? t(copy.agentManager) : capability?.displayName ?? t(copy.heading)}
      description={t(copy.help)} leading={<span className="planner-page-mark" aria-hidden="true"><CalendarCheck size={21} /></span>} />
    <div className="source-intents-board">
      <div className="source-intent-actions source-intent-toolbar">
        <h2>{t(copy.list)}</h2>
        {(capability || capabilities.isError) && <Button type="button" variant="secondary" size="sm" disabled={capabilities.isFetching || intents.isFetching}
          onClick={() => void (capabilities.isError ? capabilities.refetch() : intents.refetch())}>{t(copy.refresh)}</Button>}
      </div>
      {(capabilities.isLoading || intents.isLoading || exactIntent.isLoading) && <p role="status">{t(copy.loading)}</p>}
      {(capabilities.isError || intents.isError) && <p role="alert">{t(copy.unavailable)}</p>}
      {capabilities.isSuccess && !capability && <p role="status">{t(copy.sourceMissing)}</p>}
      {intents.isSuccess && !intentId && intents.data.length === 0 && <p>{t(copy.empty)}</p>}
      {intentId && !recentSelection && exactIntent.isError && <p role="status">{t(exactIntent.error instanceof ApiError && exactIntent.error.status === 404 ? copy.intentMissing : copy.unavailable)}</p>}
      {capability && capabilities.isSuccess && intents.isSuccess && <>
        {orderedEntries.length > 0 && <ul className="source-intent-list">
          {orderedEntries.map((entry) => <li key={entry.id}>
            <div className="source-intent-row">
              <Link className="source-intent-link" to={intentLink(source, entry.id)} aria-current={selected?.id === entry.id ? "location" : undefined}>
                {entry.intent.title || (source === nutritionPlannerSource && entry.intent.removed ? t(copy.noochRemoved) : entry.intent.source.objectId)}
              </Link>
              <span className="source-intent-state" role={selected?.id === entry.id ? "status" : undefined}>{t(
                entry.state === "withdrawn" && entry.intent.outcome === "completed" ? copy.completedState
                  : entry.state === "withdrawn" && source === nutritionPlannerSource ? copy.noochRemoved
                  : copy.state[entry.state],
              )}</span>
            </div>
            {selected?.id === entry.id && <IntentReview key={`${entry.intent.source.sequence}:${entry.state}:${entry.allocationRevision}`} entry={entry} capability={capability} />}
          </li>)}
        </ul>}
        {!capability.live && (source === agentWorkSource || source === agentManagerSource || source === nutritionPlannerSource || source === contentDeskSource) &&
          <IntentDelivery key={hash || source} source={source} selected={selected} handoff={handoff} />}
      </>}
    </div>
  </section></ObservatoryScene>;
}
