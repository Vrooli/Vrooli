import React, { useEffect, useState } from "react";

const path = "/api/v1/settings/review";
const states = {
  idle: "No reviews waiting", disabled: "Scheduling off", placed: "Scheduled",
  waiting_for_owner: "Awaiting your decision", unplaceable: "No available time",
  declined: "Declined", done: "Complete", partial: "Partly scheduled",
  error: "Schedule check failed", unavailable: "Planner unavailable",
};

export default function Settings({ api }) {
  const [draft, setDraft] = useState(null);
  const [status, setStatus] = useState(null);
  const [message, setMessage] = useState("");
  const [saving, setSaving] = useState(false);
  useEffect(() => {
    let active = true;
    async function refresh() {
      try {
        const data = await api(path);
        if (active) {
          setDraft(current => current ?? data.settings);
          setStatus(data.status);
        }
      } catch (error) {
        if (active) setStatus({ error: error.message });
      }
    }
    refresh();
    const timer = setInterval(refresh, 15000);
    return () => { active = false; clearInterval(timer); };
  }, [api]);

  async function save(event) {
    event.preventDefault();
    setSaving(true);
    setMessage("");
    try {
      await api(path, { method: "POST", body: JSON.stringify(draft) });
      setMessage("Settings saved.");
    } catch (error) {
      setMessage(error.message);
    } finally {
      setSaving(false);
    }
  }
  function change(key, value) {
    setMessage("");
    setDraft({ ...draft, [key]: value });
  }
  if (!draft) return <p role="status">{status?.error || "Loading settings…"}</p>;
  return (
    <form className="review-settings" onSubmit={save}>
      <div>
        <p className="eyebrow">Settings</p>
        <h2>Video reviews</h2>
        <p>Unrated videos, flagged work and requests for revision count toward your review time.</p>
        <p role="status">{status.error || (status.state
          ? <><strong>{status.pending} pending</strong> · {states[status.state] || status.state.replaceAll("_", " ")} {status.schedule ? <span>· {status.schedule}</span> : status.minutes > 0 && <span>· {status.minutes} min</span>}</>
          : "Checking the queue…")}</p>
        {status.reminder && <p>{({ off: "No reminder due", pending: "Hub reminder pending", sent: "Reminder sent to Notification Hub", planner: "Planner will remind you", unavailable: "Notification Hub unavailable" })[status.reminder]}</p>}
        <a href="?tab=review">Open review queue →</a>
      </div>
      <fieldset className="panel" disabled={saving}>
        <label><input type="checkbox" checked={draft.enabled} onChange={e => change("enabled", e.target.checked)} />Schedule with Personal Planner</label>
        <p>Reserve time on days with pending reviews. Each session opens Video Studio.</p>
        <div className="review-limits">
          {[["sessions", "Sessions per day", 1, 3], ["minutesPerItem", "Minutes per video", 1, 60], ["maxMinutes", "Session limit (min)", 10, 120]].map(([key, label, min, max]) =>
            <label key={key}>{label}
              <input required disabled={!draft.enabled} type="number" min={min} max={max} value={draft[key]} onChange={e => change(key, e.target.value === "" ? "" : Number(e.target.value))} />
            </label>)}
        </div>
        <hr />
        <label><input type="checkbox" checked={draft.notifications} onChange={e => change("notifications", e.target.checked)} />Notify me through Notification Hub</label>
        <p>Get one daily reminder between 8 am and 6 pm server time if reviews are waiting and Planner has no reminder for you.</p>
        <button className="btn" disabled={saving}>{saving ? "Saving…" : "Save settings"}</button>
        <span role="status">{message}</span>
      </fieldset>
    </form>
  );
}
