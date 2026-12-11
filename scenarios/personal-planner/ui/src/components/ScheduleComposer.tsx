import { useId, useState } from "react";
import { useQueries, useQuery } from "@tanstack/react-query";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Checkbox } from "@vrooli/react-component-library/Checkbox/1";
import { FormField } from "@vrooli/react-component-library/FormField/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Select } from "@vrooli/react-component-library/Select/1";
import { fetchExtendedScheduleCandidates, fetchScheduleCandidates, MAX_EXTENDED_SCHEDULE_CANDIDATES, MAX_SCHEDULE_CANDIDATES, workSessionPolicyQuery } from "../api/work";
import type { SchedulePreviewInput, ScheduleWorkPolicy } from "../api/calendar";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { requiresSchedulePreviewJob, scheduleDateLabel, scheduleEndDate } from "../lib/scheduleRange";
import "./ScheduleComposer.css";

const copy = strings.scheduleRange;
const policyCopy = strings.scheduleWorkPolicy;
const pageSize = 8;
const policyModes = ["standard", "together", "chunks"] as const;
type PolicyDraft = { mode: (typeof policyModes)[number]; minimum: string; setup: string };
type VersionedPolicyDraft = PolicyDraft & { revision: bigint };
const defaultPolicy: PolicyDraft = { mode: "standard", minimum: "15", setup: "0" };

export function ScheduleComposer({ today, initialDate, initialDays, initialTime, disabled, pending, onPreview }: {
  today: string;
  initialDate: string;
  initialDays: number;
  initialTime: string;
  disabled: boolean;
  pending: boolean;
  onPreview: (input: SchedulePreviewInput) => void;
}) {
  const { t, i18n } = useTranslation();
  const id = useId();
  const [extended, setExtended] = useState(false);
  const limit = extended ? MAX_EXTENDED_SCHEDULE_CANDIDATES : MAX_SCHEDULE_CANDIDATES;
  const candidates = useQuery({
    queryKey: ["work-items", "schedule-candidates", limit],
    queryFn: extended ? fetchExtendedScheduleCandidates : fetchScheduleCandidates,
    placeholderData: (previous) => previous,
  });
  const [startDate, setStartDate] = useState(initialDate);
  const [startTime, setStartTime] = useState(initialTime);
  const [preset, setPreset] = useState(String(initialDays));
  const [customDays, setCustomDays] = useState("29");
  const days = Number(preset === "custom" ? customDays : preset);
  const [selection, setSelection] = useState<Set<string> | null>(null);
  const [policyDrafts, setPolicyDrafts] = useState<Record<string, VersionedPolicyDraft>>({});
  const [filter, setFilter] = useState("");
  const [page, setPage] = useState(0);

  const items = candidates.data?.slice(0, limit) ?? [];
  const selected = items.filter((item) => selection === null || selection.has(item.id));
  const filtered = items.filter((item) => item.title.toLocaleLowerCase().includes(filter.trim().toLocaleLowerCase()));
  const lastPage = Math.max(0, Math.ceil(filtered.length / pageSize) - 1);
  const currentPage = Math.min(page, lastPage);
  const endDate = Number.isInteger(days) && days >= 1 && days <= 90 ? scheduleEndDate(startDate, days) : "";
  const dateFormatter = new Intl.DateTimeFormat(i18n.resolvedLanguage, { dateStyle: "medium", timeZone: "UTC" });
  const [hours = NaN, minutes = NaN] = startTime.split(":").map(Number);
  const startMinutes = hours * 60 + minutes;
  const overrides = selected.flatMap(({ id: workItemId }) => {
    const draft = policyDrafts[workItemId];
    return draft && draft.mode !== "standard" ? [{ workItemId, draft }] : [];
  });
  const currentPolicies = useQueries({ queries: overrides.map(({ workItemId }) => workSessionPolicyQuery(workItemId)) });
  const workPolicies: ScheduleWorkPolicy[] = [];
  let validPolicies = true;
  for (const [index, { workItemId, draft }] of overrides.entries()) {
    const current = currentPolicies[index]?.data;
    if (!current) {
      validPolicies = false;
      continue;
    }
    if (current.policy || current.revision !== draft.revision) continue;
    const minimumChunkMinutes = draft.mode === "chunks" ? Number(draft.minimum) : 0;
    const setupMinutes = Number(draft.setup);
    if ((draft.mode === "chunks" && (!Number.isInteger(minimumChunkMinutes) || minimumChunkMinutes < 1 || minimumChunkMinutes > 480))
      || !draft.setup || !Number.isInteger(setupMinutes) || setupMinutes < 0 || setupMinutes > 120) {
      validPolicies = false;
    }
    workPolicies.push({ workItemId, minimumChunkMinutes, setupMinutes });
  }
  const input = { localDate: startDate, startMinutes, horizonDays: days, workItemIds: selected.map((item) => item.id),
    ...(workPolicies.length > 0 ? { workPolicies } : {}) };
  const deferred = requiresSchedulePreviewJob(input);
  const canPreview = Boolean(endDate && startDate >= today && startMinutes >= 0 && startMinutes < 1440 && selected.length)
    && validPolicies && !candidates.isError && !candidates.isPlaceholderData && !disabled;

  function toggleItem(workItemId: string, checked: boolean) {
    setSelection((previous) => {
      const next = new Set(previous ?? items.map((item) => item.id));
      if (checked) next.add(workItemId);
      else next.delete(workItemId);
      return next;
    });
  }

  return (
    <section className="schedule-composer" aria-label={t(copy.heading)} id="schedule-composer">
      <div className="schedule-composer-fields">
        <FormField label={t(copy.range)} optionalLabel={null} control={
          <Select disabled={disabled} value={preset} onChange={(event) => setPreset(event.target.value)}
            options={[{ value: "1", label: t(copy.day) }, { value: "7", label: t(copy.week) }, { value: "28", label: t(copy.month) }, { value: "custom", label: t(copy.custom) }]} />
        } />
        {preset === "custom" && <FormField required label={t(copy.customDays)} control={
          <Input required type="number" aria-label={t(copy.customDays)} min="1" max="90" step="1"
            value={customDays} disabled={disabled} onChange={(event) => setCustomDays(event.target.value)} />
        } />}
        <FormField label={t(copy.startDate)} required control={
          <Input required type="date" aria-label={t(copy.startDate)} min={today} value={startDate} disabled={disabled} onChange={(event) => setStartDate(event.target.value)} />
        } />
        <FormField label={t(copy.startTime)} required control={
          <Input required type="time" aria-label={t(copy.startTime)} value={startTime} disabled={disabled} onChange={(event) => setStartTime(event.target.value)} />
        } />
      </div>
      {endDate && endDate !== startDate && <p>{t(copy.dates, { start: scheduleDateLabel(startDate, dateFormatter), end: scheduleDateLabel(endDate, dateFormatter) })}</p>}
      {(candidates.isLoading || candidates.isPlaceholderData) && <p role="status">{t(copy.loading)}</p>}
      {candidates.isError && <p role="alert">{t(copy.failedToLoad)} <Button type="button" variant="secondary" size="sm" onClick={() => void candidates.refetch()} disabled={candidates.isFetching}>{t(copy.retry)}</Button></p>}
      {!candidates.isLoading && !candidates.isError && (
        items.length > 0 ? (
          <details className="schedule-composer-candidates">
            <summary tabIndex={0}>{t(copy.selected, { selected: selected.length, total: items.length })}</summary>
            {items.length === limit && <p>{t(copy.candidateLimit, { limit })}</p>}
            {items.length === limit && !extended && <Button type="button" variant="secondary" size="sm" disabled={disabled} onClick={() => {
              setPage(0);
              setExtended(true);
            }}>{t(copy.expandCandidates)}</Button>}
            <div className="schedule-composer-filter">
              <FormField label={t(copy.findWork)} optionalLabel={null} control={
                <Input type="search" value={filter} disabled={disabled} onChange={(event) => { setFilter(event.target.value); setPage(0); }} />
              } />
              <div className="schedule-composer-actions">
                <Button type="button" variant="secondary" size="sm" disabled={disabled || selected.length === items.length} onClick={() => setSelection(null)}>{t(copy.selectAll)}</Button>
                <Button type="button" variant="secondary" size="sm" disabled={disabled || !selected.length} onClick={() => setSelection(new Set())}>{t(copy.clear)}</Button>
              </div>
            </div>
            {filtered.length === 0 && <p>{t(copy.noMatch)}</p>}
            <ul>
              {filtered.slice(currentPage * pageSize, (currentPage + 1) * pageSize).map((item, index) => {
                const inputId = `${id}-candidate-${index}`;
                const active = selection === null || selection.has(item.id);
                return (
                  <li key={item.id}>
                    <Checkbox id={inputId} checked={active} disabled={disabled}
                      onCheckedChange={(checked) => toggleItem(item.id, checked)} />
                    <label htmlFor={inputId}>{item.title}</label>
                    <CandidateSessionOptions workItemId={item.id} draft={policyDrafts[item.id]} disabled={disabled || !active}
                      onChange={(draft) => setPolicyDrafts((previous) => ({ ...previous, [item.id]: draft }))} />
                  </li>
                );
              })}
            </ul>
            {lastPage > 0 && (
              <div className="schedule-composer-actions">
                <Button type="button" variant="secondary" size="sm" disabled={disabled || currentPage === 0} onClick={() => setPage(currentPage - 1)}>{t(copy.previous)}</Button>
                <span role="status">{t(copy.page, { page: currentPage + 1, total: lastPage + 1 })}</span>
                <Button type="button" variant="secondary" size="sm" disabled={disabled || currentPage === lastPage} onClick={() => setPage(currentPage + 1)}>{t(copy.next)}</Button>
              </div>
            )}
          </details>
        ) : <p>{t(copy.empty)}</p>
      )}
      <Button type="button" variant="primary" disabled={!canPreview} pending={pending} pendingLabel={t(copy.previewing)}
        onClick={() => onPreview(input)}>
        {t(deferred ? copy.startBackground : copy.preview)}
      </Button>
    </section>
  );
}

type CandidatePolicyProps = {
  workItemId: string;
  draft?: VersionedPolicyDraft;
  disabled: boolean;
  onChange: (draft: VersionedPolicyDraft) => void;
};

function CandidateSessionOptions({ workItemId, draft, disabled, onChange }: CandidatePolicyProps) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  return <details className="schedule-work-policy" onToggle={(event) => setOpen(event.currentTarget.open)}>
    <summary tabIndex={0}>{t(policyCopy.options)}</summary>
    {open && <CandidateSessionFields workItemId={workItemId} draft={draft} disabled={disabled} onChange={onChange} />}
  </details>;
}

function CandidateSessionFields({ workItemId, draft, disabled, onChange }: CandidatePolicyProps) {
  const { t } = useTranslation();
  const copy = strings.workSessionPolicy;
  const current = useQuery(workSessionPolicyQuery(workItemId));
  if (current.isError) return <div className="schedule-composer-actions">
    <p role="alert">{t(copy.loadFailed)}</p>
    <Button type="button" variant="secondary" size="sm" disabled={current.isFetching} onClick={() => void current.refetch()}>{t(copy.reload)}</Button>
  </div>;
  if (!current.data) return <p role="status">{t(copy.loading)}</p>;
  if (current.data.policy) return <p>{t(policyCopy.savedHint)}</p>;

  const { revision } = current.data;
  const policy = draft?.revision === revision ? draft : defaultPolicy;
  const locked = disabled || current.isFetching;
  const update = (change: Partial<PolicyDraft>) => onChange({ ...policy, ...change, revision });
  return <>
    <p>{t(policyCopy.draftHint)}</p>
    <div className="schedule-composer-fields">
      <FormField label={t(policyCopy.format)} optionalLabel={null} control={
        <Select aria-label={t(policyCopy.format)} value={policy.mode} disabled={locked}
          onChange={(event) => {
            const mode = policyModes.find((value) => value === event.currentTarget.value);
            if (mode) update({ mode });
          }}
          options={policyModes.map((mode) => ({ value: mode, label: t(policyCopy[mode]) }))} />
      } />
      {policy.mode === "chunks" && <FormField label={t(policyCopy.minimum)} required control={
        <Input aria-label={t(policyCopy.minimum)} type="number" min="1" max="480" step="1" value={policy.minimum}
          disabled={locked} onChange={(event) => update({ minimum: event.target.value })} />
      } />}
      {policy.mode !== "standard" && <FormField label={t(policyCopy.setup)} required control={
        <Input aria-label={t(policyCopy.setup)} type="number" min="0" max="120" step="1" value={policy.setup}
          disabled={locked} onChange={(event) => update({ setup: event.target.value })} />
      } />}
    </div>
  </>;
}
