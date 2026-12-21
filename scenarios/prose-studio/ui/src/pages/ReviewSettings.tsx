import { useEffect, useState } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { reviewSettings, type ReviewPreferences } from "../api/review";

const placement: Record<string, string> = {
  idle: "No time needed",
  disabled: "Scheduling off",
  unavailable: "Planner unavailable",
  placed: "Scheduled",
  waiting_for_owner: "Waiting for your decision in Personal Planner",
  unplaceable: "No time available",
  declined: "Declined",
  done: "Completed",
  partial: "Partly scheduled",
  error: "Could not sync with Personal Planner",
};

const fields = [
  ["sessions", "Sessions per day", 1, 3],
  ["minutesPerItem", "Minutes per draft", 1, 60],
  ["maxMinutes", "Max minutes per session", 10, 120],
] as const;

export function ReviewSettings() {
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
    const timer = window.setInterval(refresh, 15000);
    return () => { active = false; window.clearInterval(timer); };
  }, []);

  return (
    <form className="max-w-2xl rounded-control border border-app-border p-4 sm:p-6"
      onChange={() => { setMessage(""); setError(""); }}
      onSubmit={async event => {
        event.preventDefault();
        if (!draft || saving) return;
        setSaving(true);
        try {
          await reviewSettings(draft);
          setMessage("Review settings saved.");
          setError("");
        } catch {
          setError("Could not save review settings. Try again.");
        } finally {
          setSaving(false);
        }
      }}>
      <h3 className="text-lg font-semibold">Draft reviews</h3>
      <p className="mb-4 text-sm text-app-muted-foreground" role="status">
        {offline ? "Could not refresh review settings. Retrying…" : !status ? "Checking review settings…" : !status.state ? "Checking review queue…" :
          [status.pending + " open", placement[status.state] ?? status.state, status.schedule || (status.minutes > 0 && status.minutes + " min"), status.reminder && "Reminder " + status.reminder.replace(/_/g, " ")].filter(Boolean).join(" · ")}
      </p>
      {draft && <fieldset disabled={saving} className="grid gap-4">
        <label className="flex items-start gap-3">
          <input className="mt-1 size-5 shrink-0" type="checkbox" checked={draft.enabled}
            onChange={e => setDraft({...draft, enabled: e.target.checked})} />
          <span>Schedule reviews in Personal Planner
            <small className="block text-sm text-app-muted-foreground">Reserve time for open drafts. Each session links to the review page.</small>
          </span>
        </label>
        <fieldset disabled={!draft.enabled} className="grid gap-3 sm:grid-cols-3 disabled:opacity-60">
          {fields.map(([key, label, min, max]) => (
            <label key={key} className="flex items-center justify-between gap-2 text-sm sm:grid">
              {label}
              <input type="number" required min={min} max={max} value={draft[key] || ""}
                className="w-24 rounded-control border border-app-border bg-transparent p-2 sm:w-full"
                onChange={e => setDraft({...draft, [key]: Number(e.target.value)})} />
            </label>
          ))}
        </fieldset>
        <label className="flex items-start gap-3 border-t border-app-border pt-4">
          <input className="mt-1 size-5 shrink-0" type="checkbox" checked={draft.notifications}
            onChange={e => setDraft({...draft, notifications: e.target.checked})} />
          <span>Remind me through Notification Hub
            <small className="block text-sm text-app-muted-foreground">Once a day near your first session or around 10 am without a booking if drafts are open and Personal Planner has no reminder.</small>
          </span>
        </label>
        <div className="flex flex-wrap items-center gap-3">
          <Button type="submit">{saving ? "Saving…" : "Save review settings"}</Button>
          <span role="status">{message}</span>
          {error && <span role="alert">{error}</span>}
        </div>
      </fieldset>}
    </form>
  );
}
