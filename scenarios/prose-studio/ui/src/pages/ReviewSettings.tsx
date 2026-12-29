import { useTranslation } from "../i18n";
import { strings } from "../consts/strings";
import { useEffect, useState } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { reviewSettings, type ReviewPreferences } from "../api/review";

const placement: Partial<Record<string, (typeof strings.reviewSchedule)[keyof typeof strings.reviewSchedule]>> = {
  idle: strings.reviewSchedule.idle,
  disabled: strings.reviewSchedule.disabled,
  unavailable: strings.reviewSchedule.unavailable,
  placed: strings.reviewSchedule.placed,
  waiting_for_owner: strings.reviewSchedule.waiting_for_owner,
  unplaceable: strings.reviewSchedule.unplaceable,
  declined: strings.reviewSchedule.declined,
  done: strings.reviewSchedule.done,
  partial: strings.reviewSchedule.partial,
  error: strings.reviewSchedule.error,
};

const fields = [
  ["sessions", strings.reviewSchedule.sessions, 1, 3],
  ["minutesPerItem", strings.reviewSchedule.minutesPerItem, 1, 60],
  ["maxMinutes", strings.reviewSchedule.maxMinutes, 10, 120],
] as const;

export function ReviewSettings() {
  const { t } = useTranslation();

  const [draft, setDraft] = useState<ReviewPreferences>();
  const [status, setStatus] = useState<Awaited<ReturnType<typeof reviewSettings>>["status"]>();
  const [offline, setOffline] = useState(false);
  const [saving, setSaving] = useState(false);
  const [message, setMessage] = useState("");
  const [error, setError] = useState("");

  useEffect(() => {
    let active = true;
    async function refresh() {
      try {
        const result = await reviewSettings();
        if (!active) return;
        setDraft(current => current ?? result.settings);
        setStatus(result.status);
        setOffline(false);
      } catch {
        if (active) setOffline(true);
      }
    }
    void refresh();
    const timer = window.setInterval(() => void refresh(), 15000);
    return () => { active = false; window.clearInterval(timer); };
  }, []);

  const placementKey = status?.state ? placement[status.state] : undefined;

  async function save() {
    if (!draft || saving) return;
    setSaving(true);
    try {
      const result = await reviewSettings(draft);
      setStatus(result.status);
      setMessage(t(strings.reviewSchedule.saved));
      setError("");
    } catch {
      setError(t(strings.reviewSchedule.saveFailed));
    } finally {
      setSaving(false);
    }
  }

  return (
    <form className="max-w-2xl rounded-control border border-app-border p-4 sm:p-6"
      onChange={() => { setMessage(""); setError(""); }}
      onSubmit={event => { event.preventDefault(); void save(); }}>
      <h3 className="text-lg font-semibold">{t(strings.reviewSchedule.draftReviews)}</h3>
      <p className="mb-4 text-sm text-app-muted-foreground" role="status">
        {offline ? t(strings.reviewSchedule.offline) : !status ? t(strings.reviewSchedule.checking) : !status.state ? t(strings.reviewSchedule.checkingQueue) :
          [t(strings.reviewSchedule.open, { count: status.pending }), placementKey ? t(placementKey) : status.state, status.schedule || (status.minutes > 0 && t(strings.reviewSchedule.minutes, { count: status.minutes })), status.reminder && t(strings.reviewSchedule.reminder, { name: status.reminder.replace(/_/g, " ") })].filter(Boolean).join(" · ")}
      </p>
      {draft && <fieldset disabled={saving} className="grid gap-4">
        <label className="flex items-start gap-3">
          <input className="mt-1 size-5 shrink-0" type="checkbox" checked={draft.enabled}
            onChange={e => setDraft({...draft, enabled: e.target.checked})} />
          <span>{t(strings.reviewSchedule.scheduleReviewsInPersonalPlanner)} <small className="block text-sm text-app-muted-foreground">{t(strings.reviewSchedule.reserveTimeForOpenDraftsEachSessionOpensDraftsTha)}</small>
          </span>
        </label>
        <fieldset disabled={!draft.enabled} className="grid gap-3 sm:grid-cols-3 disabled:opacity-60">
          {fields.map(([key, label, min, max]) => (
            <label key={key} className="flex items-center justify-between gap-2 text-sm sm:grid">
              {t(label)}
              <input type="number" required min={min} max={max} value={draft[key] || ""}
                className="w-24 rounded-control border border-app-border bg-transparent p-2 sm:w-full"
                onChange={e => setDraft({...draft, [key]: Number(e.target.value)})} />
            </label>
          ))}
        </fieldset>
        <label className="flex items-start gap-3 border-t border-app-border pt-4">
          <input className="mt-1 size-5 shrink-0" type="checkbox" checked={draft.notifications}
            onChange={e => setDraft({...draft, notifications: e.target.checked})} />
          <span>{t(strings.reviewSchedule.remindMeThroughNotificationHub)} <small className="block text-sm text-app-muted-foreground">{t(strings.reviewSchedule.onceADayNearYourFirstSessionOrAround10AmWithoutAB)}</small>
          </span>
        </label>
        <div className="flex flex-wrap items-center gap-3">
          <Button type="submit">{saving ? t(strings.reviewSchedule.saving) : t(strings.reviewSchedule.save)}</Button>
          <span role="status">{message}</span>
          {error && <span role="alert">{error}</span>}
        </div>
      </fieldset>}
    </form>
  );
}
