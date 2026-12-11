import { useRef, useState, type FormEvent } from "react";
import { Code, ConnectError } from "@connectrpc/connect";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Button } from "@vrooli/react-component-library/Button/2";
import { FormField } from "@vrooli/react-component-library/FormField/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Select } from "@vrooli/react-component-library/Select/1";

import {
  fetchWorkPrerequisites,
  newWorkItemIdempotencyKey,
  setWorkPrerequisites,
  type SetWorkPrerequisitesInput,
  type WorkItem,
  type WorkPrerequisiteInput,
  type WorkPrerequisitesView,
} from "../api/work";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { localParts, matchingInstants } from "../lib/mealBlock";
import "./WorkPrerequisites.css";

const copy = strings.workPrerequisites;
type CopyKey = (typeof copy)[keyof typeof copy];
type WorkChoice = Pick<WorkItem, "id" | "title">;
type Props = {
  workItem: WorkChoice;
  workItems: readonly WorkChoice[];
  timezone: string;
  disabled?: boolean;
  onSaved: () => void;
};
type Bound = { local: string; original?: string };
type Row = {
  key: number;
  kind: "work" | "wait";
  workItemId: string;
  label: string;
  earliest: Bound;
  latest: Bound;
  lag: string;
  state?: string;
  releasedAt?: string;
};
type Feedback = { type: "saved" | "stale" | "rejected" | "uncertain"; message: CopyKey };

function blankRow(key: number, kind: Row["kind"]): Row {
  return { key, kind, workItemId: "", label: "", earliest: { local: "" }, latest: { local: "" }, lag: "0" };
}

function toBound(instant: string, timezone: string): Bound {
  if (!instant) return { local: "" };
  const { date, time } = localParts(new Date(instant), timezone);
  return { local: `${date}T${time}`, original: instant };
}

function toRows(view: WorkPrerequisitesView, timezone: string): Row[] {
  return view.prerequisites.flatMap(({ dependency, state, releasedAt }, index): Row[] => {
    const source = dependency?.prerequisite;
    if (source?.case === "workItemId") return [{
      ...blankRow(index, "work"), workItemId: source.value, lag: String(dependency?.lagMinutes ?? 0), state, releasedAt,
    }];
    if (source?.case === "passiveWait") return [{
      ...blankRow(index, "wait"), label: source.value.label, lag: String(dependency?.lagMinutes ?? 0), state, releasedAt,
      earliest: toBound(source.value.releaseEarliest, timezone), latest: toBound(source.value.releaseLatest, timezone),
    }];
    return [];
  });
}

function toInstant(bound: Bound, timezone: string): string | null {
  if (bound.original) return bound.original;
  if (!bound.local) return "";
  const [date, time] = bound.local.split("T");
  if (!date || !time) return null;
  const matches = matchingInstants(date, time, timezone);
  return matches.length === 1 ? matches[0]?.toISOString() ?? null : null;
}

function prerequisitesForSave(rows: Row[], timezone: string): WorkPrerequisiteInput[] | CopyKey {
  const seen = new Set<string>();
  const dependencies: WorkPrerequisiteInput[] = [];
  for (const row of rows) {
    const lagMinutes = Number(row.lag);
    if (!Number.isInteger(lagMinutes) || lagMinutes < 0 || lagMinutes > 2147483647) return copy.invalidLag;
    if (row.kind === "work") {
      if (!row.workItemId || seen.has(row.workItemId)) return copy.distinctWork;
      seen.add(row.workItemId);
      dependencies.push({ lagMinutes, prerequisite: { case: "workItemId", value: row.workItemId } });
      continue;
    }
    const label = row.label.trim();
    if (!label) return copy.waitNeedsLabel;
    const releaseEarliest = toInstant(row.earliest, timezone);
    const releaseLatest = toInstant(row.latest, timezone);
    if (releaseEarliest === null || releaseLatest === null) return copy.invalidTime;
    if (releaseLatest && (!releaseEarliest || Date.parse(releaseLatest) < Date.parse(releaseEarliest))) return copy.invalidRange;
    dependencies.push({ lagMinutes, prerequisite: { case: "passiveWait", value: { label, releaseEarliest, releaseLatest } } });
  }
  return dependencies;
}

export function WorkPrerequisites(props: Props) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  return (
    <details className="work-prerequisites" onToggle={(event) => setOpen(event.currentTarget.open)}>
      <summary>{t(copy.title)}</summary>
      {open && <LoadedPrerequisites key={props.workItem.id} {...props} />}
    </details>
  );
}

function LoadedPrerequisites(props: Props) {
  const { t } = useTranslation();
  const key = ["work-prerequisites", props.workItem.id];
  const current = useQuery({
    queryKey: key,
    queryFn: ({ signal }) => fetchWorkPrerequisites(props.workItem.id, signal),
    refetchOnWindowFocus: false,
  });
  if (!current.data) return current.isError
    ? <><p role="alert">{t(copy.loadFailed)}</p><Button type="button" variant="secondary" onClick={() => void current.refetch()}>{t(copy.reload)}</Button></>
    : <p role="status">{t(copy.loading)}</p>;
  return <PrerequisiteDraft {...props} initial={current.data} reload={async () => {
    const response = await current.refetch();
    if (response.error || !response.data) throw response.error ?? new Error("No prerequisite data");
    return response.data;
  }} />;
}

function PrerequisiteDraft({ workItem, workItems, timezone, disabled, onSaved, initial, reload }: Props & {
  initial: WorkPrerequisitesView;
  reload: () => Promise<WorkPrerequisitesView>;
}) {
  const { t, i18n } = useTranslation();
  const client = useQueryClient();
  const [base, setBase] = useState(initial);
  const [rows, setRows] = useState(() => toRows(initial, timezone));
  const [dirty, setDirty] = useState(false);
  const [feedback, setFeedback] = useState<Feedback>();
  const [refreshing, setRefreshing] = useState(false);
  const sequence = useRef(initial.prerequisites.length);
  const pending = useRef<SetWorkPrerequisitesInput>();
  const sending = useRef(false);
  const dateFormatter = new Intl.DateTimeFormat(i18n.resolvedLanguage ?? i18n.language, {
    dateStyle: "medium", timeStyle: "short", timeZone: timezone,
  });
  const chooseWork = workItems.filter((item) => item.id !== workItem.id).map((item) => ({ value: item.id, label: item.title }));

  function load(view: WorkPrerequisitesView) {
    setBase(view);
    setRows(toRows(view, timezone));
    setDirty(false);
    sequence.current = view.prerequisites.length;
  }

  function edit(next: Row[]) {
    setRows(next);
    setDirty(true);
    setFeedback(undefined);
  }

  const saveMutation = useMutation({
    mutationFn: setWorkPrerequisites,
    onSuccess: async (saved) => {
      pending.current = undefined;
      load(saved);
      setFeedback({ type: "saved", message: copy.saved });
      client.setQueryData(["work-prerequisites", workItem.id], saved);
      onSaved();
      await Promise.all([
        client.invalidateQueries({ queryKey: ["forecast"] }),
        client.invalidateQueries({ queryKey: ["forecast-history"] }),
        client.invalidateQueries({ queryKey: ["work-items"], exact: true }),
        client.invalidateQueries({ queryKey: ["today-allocations"] }),
        client.invalidateQueries({ queryKey: ["today-signals"] }),
      ]);
    },
    onError: (error) => {
      const failure = ConnectError.from(error);
      if (failure.code === Code.Aborted || failure.code === Code.NotFound || failure.code === Code.AlreadyExists) {
        pending.current = undefined;
        setFeedback({ type: "stale", message: copy.stale });
      } else if (failure.code === Code.InvalidArgument || failure.code === Code.FailedPrecondition) {
        pending.current = undefined;
        setFeedback({ type: "rejected", message: failure.rawMessage.includes("dependency cycle") ? copy.cycle : copy.rejected });
      } else {
        setFeedback({ type: "uncertain", message: copy.uncertain });
      }
    },
    onSettled: () => { sending.current = false; },
  });

  const locked = disabled || refreshing || saveMutation.isPending || feedback?.type === "stale" || feedback?.type === "uncertain";

  function submit(event: FormEvent) {
    event.preventDefault();
    if (disabled || !dirty || sending.current || feedback?.type === "stale") return;
    if (!pending.current) {
      const prerequisites = prerequisitesForSave(rows, timezone);
      if (typeof prerequisites === "string") {
        setFeedback({ type: "rejected", message: prerequisites });
        return;
      }
      pending.current = { workItemId: workItem.id, expectedRevision: base.revision, idempotencyKey: newWorkItemIdempotencyKey(), prerequisites };
    }
    sending.current = true;
    saveMutation.mutate(pending.current);
  }

  async function refresh() {
    setRefreshing(true);
    try {
      load(await reload());
      setFeedback(undefined);
    } catch {
      setFeedback({ type: "stale", message: copy.loadFailed });
    } finally {
      setRefreshing(false);
    }
  }

  const update = (row: Row, patch: Partial<Row>) => edit(rows.map((current) => current.key === row.key ? { ...current, ...patch } : current));
  return (
    <form className="work-prerequisites-form" aria-label={t(copy.forWork, { title: workItem.title })} onSubmit={submit}>
      <p>{t(copy.hint)}</p>
      {rows.length === 0 && <p>{t(copy.empty)}</p>}
      {rows.map((row) => (
        <fieldset key={row.key} className="work-prerequisite-row" disabled={locked}>
          <legend>{t(row.kind === "work" ? copy.work : copy.wait)}</legend>
          {row.kind === "work" ? (
            <FormField label={t(copy.chooseWork)} required control={<Select value={row.workItemId}
              options={[
                { value: "", label: t(copy.choosePlaceholder), disabled: true },
                ...(!row.workItemId || chooseWork.some((option) => option.value === row.workItemId) ? [] : [{ value: row.workItemId, label: t(copy.unavailableWork) }]),
                ...chooseWork,
              ]}
              onValueChange={(workItemId) => update(row, { workItemId, state: undefined, releasedAt: undefined })} />} />
          ) : (
            <>
              <FormField label={t(copy.waitLabel)} required control={<Input required value={row.label} onChange={(event) => update(row, { label: event.target.value })} />} />
              <div className="work-prerequisite-bounds">
                <FormField label={t(copy.release)} optionalLabel={null} control={<Input type="datetime-local" value={row.earliest.local}
                  onChange={(event) => update(row, { earliest: { local: event.target.value }, state: undefined, releasedAt: undefined })} />} />
                <FormField label={t(copy.latest)} optionalLabel={null} control={<Input type="datetime-local" value={row.latest.local}
                  onChange={(event) => update(row, { latest: { local: event.target.value }, state: undefined, releasedAt: undefined })} />} />
                <small>{t(copy.localTime, { timezone })}</small>
              </div>
            </>
          )}
          <FormField label={t(copy.lag)} optionalLabel={null} control={<Input type="number" min="0" max={2147483647} step="1" value={row.lag}
            onChange={(event) => update(row, { lag: event.target.value, state: undefined, releasedAt: undefined })} />} />
          <div className="work-prerequisite-actions">
            {row.state === "known" && row.releasedAt && <small>{t(copy.releasesAt, { time: dateFormatter.format(new Date(row.releasedAt)) })}</small>}
            {row.state === "pending" && <small>{t(copy.pending)}</small>}
            {row.state === "unknown" && <small>{t(copy.unknown)}</small>}
            <Button type="button" variant="secondary" size="sm" onClick={() => edit(rows.filter((current) => current.key !== row.key))}>{t(copy.remove)}</Button>
          </div>
        </fieldset>
      ))}
      <div className="work-prerequisite-actions">
        {chooseWork.length > 0 && <Button type="button" variant="secondary" disabled={locked} onClick={() => edit([...rows, blankRow(sequence.current++, "work")])}>{t(copy.addWork)}</Button>}
        <Button type="button" variant="secondary" disabled={locked} onClick={() => edit([...rows, blankRow(sequence.current++, "wait")])}>{t(copy.addWait)}</Button>
        <Button type="submit" variant="primary" disabled={disabled || !dirty || saveMutation.isPending || feedback?.type === "stale"}>
          {t(feedback?.type === "uncertain" ? copy.retry : copy.save)}
        </Button>
        {feedback?.type === "stale" && <Button type="button" variant="secondary" disabled={refreshing} onClick={() => void refresh()}>{t(copy.reload)}</Button>}
      </div>
      {saveMutation.isPending && <p role="status">{t(copy.saving)}</p>}
      {feedback && <p role={feedback.type === "saved" ? "status" : "alert"}>{t(feedback.message)}</p>}
    </form>
  );
}
