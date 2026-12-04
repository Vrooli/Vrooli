import { useState, type FormEvent } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { CalendarClock } from "lucide-react";
import { Trans } from "react-i18next";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { formatDate } from "../../i18n/format";
import { dismissWeeklyDraft, getWeeklyDraft, scheduleWeeklyDraft, weeklyDraftQueryKey, type WeeklyDraftProposal, type WeeklyDraftSchedule } from "../../api/weeklyDrafts";

const copy = strings.weeklyDraft;
// Schedule weekdays are numbered from Sunday. Use one UTC week to format their names.
const weekdays = Array.from({ length: 7 }, (_, day) => Date.UTC(2024, 0, 7 + day));

function DraftDate({ date }: { date: string }) {
  const label = formatDate(new Date(date + "T12:00:00Z"), { dateStyle: "medium", timeZone: "UTC" });
  return <time dateTime={date}>{label}</time>;
}

function ScheduleForm({ schedule, onSave, pending }: {
  schedule: WeeklyDraftSchedule;
  onSave: (input: Pick<WeeklyDraftSchedule, "enabled" | "weekday" | "localTime" | "timezone">) => void;
  pending: boolean;
}) {
  const { t } = useTranslation();
  const [enabled, setEnabled] = useState(schedule.enabled);
  const [weekday, setWeekday] = useState(schedule.weekday);
  const [localTime, setLocalTime] = useState(schedule.localTime);
  const [timezone, setTimezone] = useState(schedule.timezone || Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC");
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    onSave({ enabled, weekday, localTime, timezone: timezone.trim() });
  }
  return <form onSubmit={submit} className="space-y-3" aria-label={t(copy.schedule)}>
    <label className="flex items-center gap-2"><input type="checkbox" checked={enabled} onChange={(event) => setEnabled(event.target.checked)} /> {t(copy.enable)}</label>
    <div className="grid gap-3 sm:grid-cols-3">
      <label className="grid gap-1 text-sm">{t(copy.day)}<select className="rounded border bg-app-surface p-2" value={weekday} onChange={(event) => setWeekday(Number(event.target.value))}>{weekdays.map((day, index) => <option key={day} value={index}>{formatDate(day, { weekday: "long", timeZone: "UTC" })}</option>)}</select></label>
      <label className="grid gap-1 text-sm">{t(copy.localTime)}<input className="rounded border bg-app-surface p-2" type="time" value={localTime} required onChange={(event) => setLocalTime(event.target.value)} /></label>
      <label className="grid gap-1 text-sm">{t(copy.timeZone)}<input className="rounded border bg-app-surface p-2" value={timezone} dir="ltr" required onChange={(event) => setTimezone(event.target.value)} spellCheck={false} /></label>
    </div>
    <button type="submit" className="week-quiet-button" disabled={pending}>{t(pending ? copy.saving : copy.saveSchedule)}</button>
  </form>;
}

export function WeeklyDraftControls({ workspaceId, preventReview, onReview, expanded }: {
  workspaceId: string;
  preventReview: boolean;
  expanded?: boolean;
  onReview: (proposal: WeeklyDraftProposal) => void;
}) {
  const { t } = useTranslation();
  const cache = useQueryClient();
  const key = weeklyDraftQueryKey(workspaceId);
  const status = useQuery({ queryKey: key, queryFn: () => getWeeklyDraft(workspaceId), retry: false, staleTime: 60_000, refetchInterval: 60_000 });
  const save = useMutation({ mutationFn: (input: Parameters<typeof scheduleWeeklyDraft>[1]) => scheduleWeeklyDraft(workspaceId, input), onSuccess: (response) => { cache.setQueryData(key, response); } });
  const dismiss = useMutation({ mutationFn: (period: string) => dismissWeeklyDraft(workspaceId, period), onSuccess: (response) => { cache.setQueryData(key, response); } });
  const schedule = status.data?.schedule;
  const notice = status.data?.latestDraft;
  const body = <div className="space-y-3">
      {status.isPending && <p role="status">{t(copy.loading)}</p>}
      {status.isError && <p role="status">{t(copy.unavailable)}</p>}
      {notice && <section className="space-y-2" aria-label={t(copy.scheduledDraftReady)}>
        <p><Trans i18nKey={copy.dates} t={t} components={{
          startDate: <DraftDate date={notice.fromDate} />, endDate: <DraftDate date={notice.toDate} />,
        }} /></p>
        <div className="flex flex-wrap gap-2">
          <button type="button" className="week-quiet-button" disabled={preventReview} onClick={() => onReview(notice)}>{t(copy.review)}</button>
          <button type="button" className="week-quiet-button" disabled={dismiss.isPending} onClick={() => dismiss.mutate(notice.period)}>{t(copy.dismiss)}</button>
        </div>
        {preventReview && <small>{t(copy.saveBeforeReview)}</small>}
        {dismiss.isError && <p role="alert">{t(copy.dismissError)}</p>}
      </section>}
      {schedule && <>
        <p className="text-sm text-app-muted-foreground">{t(copy.reviewFirst)}</p>
        <ScheduleForm key={JSON.stringify(schedule)} schedule={schedule} onSave={(input) => save.mutate(input)} pending={save.isPending} />
        {save.isSuccess && <p role="status">{t(copy.scheduleSaved)}</p>}
        {save.isError && <p role="alert">{t(copy.saveError, { timezone: "America/New_York" })}</p>}
      </>}
    </div>;
  if (expanded) return body;
  return <details className="rounded-lg border border-app-border bg-app-surface p-4" open={notice ? true : undefined}>
    <summary className="cursor-pointer">
      <span className="inline-flex items-center gap-2"><CalendarClock size={17} aria-hidden="true" /> {t(copy.title)}</span>
      {notice && <span className="ms-2 rounded-full bg-app-surface-muted px-2 py-1 text-sm" role="status">{t(copy.ready)}</span>}
    </summary>
    <div className="mt-4">{body}</div>
  </details>;
}
