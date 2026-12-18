import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Button } from "@vrooli/react-component-library/Button/2";
import { FormField } from "@vrooli/react-component-library/FormField/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import { SettingsList } from "@vrooli/react-component-library/SettingsList/1";
import { Switch } from "@vrooli/react-component-library/Switch/1";

import { API_BASE, plannerFetch } from "../../api/client";
import { isCount, isRecord, readPrivateResponse } from "../../api/privateResponse";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";

const copy = strings.pages.notificationDelivery;
const kinds = ["fixed", "stop", "focus", "upcoming", "overdue", "goal", "risk", "review", "portfolio", "connection"] as const;
const statuses = ["in_app", "waiting", "accepted", "retrying", "unresolved", "setup_required", "authority_unavailable"] as const;
type Kind = (typeof kinds)[number];
type Preferences = { kinds: Kind[]; review_minute: number; transition_minutes: number };
type DeliveryStatus = Preferences & {
  available: boolean;
  status: (typeof statuses)[number];
};
const path = `${API_BASE}/api/v1/review/reminder-delivery`;
const settingsKey = ["reminder-delivery"] as const;

function isDeliveryStatus(value: unknown): value is DeliveryStatus {
  return isRecord(value)
    && typeof value.available === "boolean"
    && Array.isArray(value.kinds)
    && value.kinds.every((kind: unknown) => kinds.some((supported) => supported === kind))
    && isCount(value.review_minute) && value.review_minute < 1440
    && isCount(value.transition_minutes) && value.transition_minutes <= 120
    && statuses.some((status) => status === value.status);
}

async function readSettings(): Promise<DeliveryStatus> {
  const response = await plannerFetch(path, { cache: "no-store" });
  return readPrivateResponse(response, isDeliveryStatus);
}

async function writeSettings(input: Preferences): Promise<DeliveryStatus> {
  const response = await plannerFetch(path, {
    method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify(input),
  });
  return readPrivateResponse(response, isDeliveryStatus);
}

export function NotificationDelivery() {
  const { t } = useTranslation();
  const { data } = useQuery({ queryKey: settingsKey, queryFn: readSettings, retry: false, refetchInterval: 60_000 });
  if (!data) return null;
  return (
    <SettingsList.Row className="settings-form-row" control="wide" label={t(copy.title)} hint={t(copy.hint)}>
      {data.available
        ? <DeliveryForm key={`${data.kinds.join(",")}/${data.review_minute}/${data.transition_minutes}`} data={data} />
        : <p>{t(copy.unavailable)}</p>}
    </SettingsList.Row>
  );
}

function DeliveryForm({ data }: { data: DeliveryStatus }) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [selected, setSelected] = useState(data.kinds);
  const [reviewMinute, setReviewMinute] = useState(data.review_minute);
  const [transitionMinutes, setTransitionMinutes] = useState(data.transition_minutes || 15);
  const save = useMutation({
    mutationFn: () => writeSettings({ kinds: selected, review_minute: reviewMinute, transition_minutes: transitionMinutes }),
    onSuccess: (saved) => queryClient.setQueryData(settingsKey, saved),
  });
  const reviewTime = `${String(Math.floor(reviewMinute / 60)).padStart(2, "0")}:${String(reviewMinute % 60).padStart(2, "0")}`;
  const changed = selected.join(",") !== data.kinds.join(",") || reviewMinute !== data.review_minute ||
    transitionMinutes !== (data.transition_minutes || 15);

  return (
    <form className="settings-profile-form" onSubmit={(event) => { event.preventDefault(); save.mutate(); }}>
      <div className="settings-transition-grid">
        {kinds.map((kind) => (
          <Switch key={kind} label={t(copy.kinds[kind])} checked={selected.includes(kind)} onCheckedChange={(enabled) => {
            setSelected((current) => enabled ? [...current, kind] : current.filter((item) => item !== kind));
          }} />
        ))}
      </div>
      {selected.includes("review") && (
        <FormField label={t(copy.reviewTime)} control={<Input type="time" value={reviewTime} required onChange={(event) => {
          const [hour, minute] = event.target.value.split(":").map(Number);
          if (hour !== undefined && minute !== undefined && Number.isFinite(hour) && Number.isFinite(minute)) {
            setReviewMinute(hour * 60 + minute);
          }
        }} />} />
      )}
      {selected.includes("stop") && (
        <FormField label={t(copy.transitionTime)} control={<Input type="number" min={1} max={120} value={transitionMinutes} required
          onChange={(event) => setTransitionMinutes(Number(event.target.value))} />} />
      )}
      <p aria-live="polite">{t(copy.status[data.status])}</p>
      <Button className="secondary-action" variant="secondary" type="submit" disabled={save.isPending || !changed} pending={save.isPending} pendingLabel={t(copy.saving)}>
        {t(copy.save)}
      </Button>
      {save.isError && <p role="alert">{t(copy.error)}</p>}
    </form>
  );
}
