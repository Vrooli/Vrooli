import { useState } from "react";
import { ArrowRight } from "lucide-react";
import { B, Field, LocalForm, Sheet } from "./shared";
import { request } from "./request";

export function RecordEvent({ posts, goal, close, saved }) {
  const [kind, pick] = useState("views"),
    [error, fail] = useState(""),
    [saving, setSaving] = useState(false),
    [dirty, mark] = useState(false);
  const now = new Date();
  const local = new Date(now.getTime() - now.getTimezoneOffset() * 60000)
    .toISOString()
    .slice(0, 16);
  async function submit(e) {
    if (saving) return;
    const values = Object.fromEntries(new FormData(e.target));
    const event = { ...values, kind, at: new Date(values.at).toISOString() };
    if (kind === "views") {
      event.count = Number(values.count);
      event.postId = Number(values.postId);
    }
    setSaving(true);
    fail("");
    try {
      const result = await request("/results", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(event),
      });
      saved(result.created);
    } catch (err) {
      fail(err.message);
      setSaving(false);
    }
  }
  return (
    <Sheet title="Record event" close={close}>
      <LocalForm
        className="body"
        onSubmit={submit}
        data-unsaved={dirty ? "" : undefined}
        onChange={() => mark(true)}
      >
        <Field label="What did you confirm?">
          <select
            value={kind}
            onChange={(e) => {
              pick(e.target.value);
              fail("");
            }}
          >
            <option value="views">New platform views</option>
            <option value="visit">Tagged visit</option>
            {goal === "Grow a waitlist" ? (
              <option value="signup">Completed sign-up</option>
            ) : (
              <option value="activation">First use</option>
            )}
            <option value="order">Paid order</option>
          </select>
        </Field>
        {kind === "views" ? (
          <>
            <Field label="Published post">
              <select required name="postId">
                {posts.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.name}
                  </option>
                ))}
              </select>
            </Field>
            <Field
              label="New views in this interval"
              type="number"
              name="count"
              min="1"
              max="1000000000"
              required
            />
            <small>
              Use non-overlapping intervals. Record lifetime totals separately
              in post observations.
            </small>
          </>
        ) : kind === "visit" ? (
          <>
            <Field
              key="url"
              label="Tagged landing URL from site analytics"
              type="url"
              name="taggedUrl"
              required
            />
            <small>
              Include the original source, campaign and content tags. The URL is
              discarded after validation.
            </small>
          </>
        ) : (
          <Field
            key="visit"
            name="visit"
            label="Original tagged visit ID"
            required
            maxLength={128}
          />
        )}
        <Field
          label="Observed at · local device time"
          name="at"
          type="datetime-local"
          required
          defaultValue={local}
        />
        <Field
          key={kind}
          label={kind === "visit" ? "Visit ID" : "Source receipt ID"}
          name="ref"
          required
          maxLength={128}
        />
        <small>
          Use a stable ID from the report. Keep names, emails and credentials
          out. Recorded events are permanent.
        </small>
        {error && <p role="alert">{error}</p>}
        <B cls="primary" type="submit" disabled={saving}>
          {saving ? "Saving…" : "Record event"}
          <ArrowRight />
        </B>
      </LocalForm>
    </Sheet>
  );
}
