import { useState, type FormEvent } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { CalendarClock } from "lucide-react";
import { dismissWeeklyDraft, getWeeklyDraft, scheduleWeeklyDraft, weeklyDraftQueryKey, type WeeklyDraftProposal, type WeeklyDraftSchedule } from "../../api/weeklyDrafts";

const weekdays = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];

function ScheduleForm({ schedule, onSave, pending }: {
  schedule: WeeklyDraftSchedule;
  onSave: (input: Pick<WeeklyDraftSchedule, "enabled" | "weekday" | "localTime" | "timezone">) => void;
  pending: boolean;
}) {
  const [enabled, setEnabled] = useState(schedule.enabled);
  const [weekday, setWeekday] = useState(schedule.weekday);
  const [localTime, setLocalTime] = useState(schedule.localTime);
  const [timezone, setTimezone] = useState(schedule.timezone || Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC");
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    onSave({ enabled, weekday, localTime, timezone: timezone.trim() });
  }
  return <form onSubmit={submit} className="space-y-3" aria-label="Weekly draft schedule">
    <label className="flex items-center gap-2"><input type="checkbox" checked={enabled} onChange={(event) => setEnabled(event.target.checked)} /> Prepare a weekly draft</label>
    <div className="grid gap-3 sm:grid-cols-3">
      <label className="grid gap-1 text-sm">Day<select className="rounded border bg-app-surface p-2" value={weekday} onChange={(event) => setWeekday(Number(event.target.value))}>{weekdays.map((day, index) => <option key={day} value={index}>{day}</option>)}</select></label>
      <label className="grid gap-1 text-sm">Local time<input className="rounded border bg-app-surface p-2" type="time" value={localTime} required onChange={(event) => setLocalTime(event.target.value)} /></label>
      <label className="grid gap-1 text-sm">Time zone<input className="rounded border bg-app-surface p-2" value={timezone} required onChange={(event) => setTimezone(event.target.value)} spellCheck={false} /></label>
    </div>
    <button type="submit" className="week-quiet-button" disabled={pending}>{pending ? "Saving…" : "Save schedule"}</button>
  </form>;
}

export function WeeklyDraftControls({ workspaceId, preventReview, onReview }: {
  workspaceId: string;
  preventReview: boolean;
  onReview: (proposal: WeeklyDraftProposal) => void;
}) {
  const cache = useQueryClient();
  const key = weeklyDraftQueryKey(workspaceId);
  const status = useQuery({ queryKey: key, queryFn: () => getWeeklyDraft(workspaceId), retry: false, staleTime: 60_000, refetchInterval: 60_000 });
  const save = useMutation({ mutationFn: (input: Parameters<typeof scheduleWeeklyDraft>[1]) => scheduleWeeklyDraft(workspaceId, input), onSuccess: (response) => { cache.setQueryData(key, response); } });
  const dismiss = useMutation({ mutationFn: (period: string) => dismissWeeklyDraft(workspaceId, period), onSuccess: (response) => { cache.setQueryData(key, response); } });
  const schedule = status.data?.schedule;
  const notice = status.data?.latestDraft;
  return <details className="rounded-lg border border-app-border bg-app-surface p-4" open={notice ? true : undefined}>
    <summary className="cursor-pointer">
      <span className="inline-flex items-center gap-2"><CalendarClock size={17} aria-hidden="true" /> Weekly drafts</span>
      {notice && <span className="ml-2 rounded-full bg-app-surface-muted px-2 py-1 text-sm" role="status">Ready for review</span>}
    </summary>
    <div className="mt-4 space-y-3">
      {status.isPending && <p role="status">Loading your draft schedule…</p>}
      {status.isError && <p role="status">Weekly drafts are unavailable. You can still plan your week.</p>}
      {notice && <section className="space-y-2" aria-label="Scheduled draft ready">
        <p><time dateTime={notice.fromDate}>{notice.fromDate}</time> through <time dateTime={notice.toDate}>{notice.toDate}</time></p>
        <div className="flex flex-wrap gap-2">
          <button type="button" className="week-quiet-button" disabled={preventReview} onClick={() => onReview(notice)}>Review scheduled draft</button>
          <button type="button" className="week-quiet-button" disabled={dismiss.isPending} onClick={() => dismiss.mutate(notice.period)}>Dismiss reminder</button>
        </div>
        {preventReview && <small>Save your current edits before reviewing another draft.</small>}
        {dismiss.isError && <p role="alert">The reminder could not be dismissed. Try again.</p>}
      </section>}
      {schedule && <>
        <p className="text-sm text-app-muted-foreground">Review drafts in Nooch before saving them. Reminders appear here.</p>
        <ScheduleForm key={JSON.stringify(schedule)} schedule={schedule} onSave={(input) => save.mutate(input)} pending={save.isPending} />
        {save.isSuccess && <p role="status">Weekly draft schedule saved.</p>}
        {save.isError && <p role="alert">Check the time and use an IANA time zone such as America/New_York.</p>}
      </>}
    </div>
  </details>;
}
