import { useState } from "react";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Switch } from "@vrooli/react-component-library/Switch/1";
import { request } from "../api/studio";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

type Settings = { enabled: boolean; notifications: boolean; sessions: number; minutesPerItem: number; maxMinutes: number };
type Response = { settings: Settings; status: { schedule?: string; pending: number; state: string; reminder: string } };
const key = ["review-settings"];
const path = "/review-settings";

export function ReviewSettings() {
  const { t } = useTranslation();
  const client = useQueryClient();
  const query = useQuery({ queryKey: key, queryFn: () => request<Response>(path), refetchInterval: 30000, retry: false });
  const [draft, edit] = useState<Settings>();
  const save = useMutation({
    mutationFn: (settings: Settings) => request<Response>(path, {
      method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify(settings),
    }),
    onSuccess(data) { client.setQueryData(key, data); edit(undefined); },
  });
  const current = draft ?? query.data?.settings;
  const status = query.data?.status;
  const labels = strings.reviewSchedule;
  const fields = [
    ["sessions", 1, 3, t(labels.sessions)],
    ["minutesPerItem", 1, 60, t(labels.minutes)],
    ["maxMinutes", 10, 120, t(labels.limit)],
  ] as const;
  return <section className="studio-section" aria-labelledby="review-schedule">
    <div className="studio-section-head">
      <h3 id="review-schedule">{t(labels.title)}</h3>
      <Link className="studio-text-link" to="/review">{t(labels.queue)}</Link>
    </div>
    {query.isError && <Button onClick={() => void query.refetch()}>{t(labels.retry)}</Button>}
    {current && <form className="studio-section" onSubmit={event => { event.preventDefault(); save.mutate(current); }}>
      <Switch label={t(labels.plan)} checked={current.enabled} disabled={save.isPending}
        onCheckedChange={enabled => edit({ ...current, enabled })} />
      {current.enabled && <div style={{ display: "grid", gap: "var(--space-sm)", gridTemplateColumns: "repeat(auto-fit,minmax(min(100%,10rem),1fr))" }}>
        {fields.map(([name, min, max, label]) => <label key={name}>{label}
          <Input type="number" inputMode="numeric" required min={min} max={max} disabled={save.isPending}
            value={Number.isNaN(current[name]) ? "" : current[name]}
            onChange={event => edit({ ...current, [name]: event.target.valueAsNumber })} />
        </label>)}
      </div>}
      <Switch label={t(labels.notify)} checked={current.notifications} disabled={save.isPending}
        onCheckedChange={notifications => edit({ ...current, notifications })} />
      <p className="studio-muted">{t(labels.hint)}</p>
      <div className="studio-section-head">
        <Button type="submit" disabled={!draft || save.isPending}>{t(labels.save)}</Button>
        {save.isError ? <span role="alert">{t(labels.failed)}</span> :
          save.isSuccess && !draft && <span role="status">{t(labels.saved)}</span>}
      </div>
    </form>}
    {status?.state && <p className="studio-muted">{t(labels.status, {
      pending: status.state === "error" ? "–" : status.pending,
      state: t(status.state in labels.states ? labels.states[status.state as keyof typeof labels.states] : labels.states.error),
      reminder: t(status.reminder in labels.reminders ? labels.reminders[status.reminder as keyof typeof labels.reminders] : labels.reminders.off),
    })}{status.schedule && <span dir="ltr"> · {status.schedule}</span>}</p>}
  </section>;
}
