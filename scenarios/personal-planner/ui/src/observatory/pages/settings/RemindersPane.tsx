import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import { useDelivery, useReminderPreferences, useSaveDelivery, useSaveReminders, type DeliveryPatch, type Reminders } from "../../data/settings";
import { reasonOf } from "../../data/rpcErrors";
import { dur } from "../../model/format";
import { LEAD_CHOICES, phoneOn, setKind, setPhone } from "../../model/reminders";
import { useToast } from "../../state/toast";
import { Switch } from "../../ui/bits";
import { LoadError, PageLoading } from "../../ui/states";
import { weekdayLabel, WEEKDAYS } from "./labels";
import { TimeSelect } from "./TimeSelect";

const copy = strings.observatory.settings.reminders;
const OFF = "off";

/**
 * In-app reminders (lead time, quiet hours) and phone delivery through
 * Notification Hub (close-the-day time, which notices go out). Phone rows are
 * read-only until the workspace has a linked owner and Notification Hub.
 */
export function RemindersPane() {
  const { t } = useTranslation();
  const toast = useToast();
  const reminders = useReminderPreferences();
  const delivery = useDelivery();
  const saveReminders = useSaveReminders();
  const saveDelivery = useSaveDelivery();

  if (reminders.isPending) return <PageLoading />;
  if (reminders.isError) return <LoadError error={reminders.error} onRetry={() => void reminders.refetch()} />;

  const failed = (error: unknown) => toast(t(copy.saveFailed, { message: reasonOf(error) }));
  const remind = (patch: Partial<Reminders>) => saveReminders.mutate(patch, { onError: failed });
  const deliver = (patch: DeliveryPatch) => saveDelivery.mutate(patch, { onError: failed });
  const r = reminders.data;
  const d = delivery.data;
  const phoneReady = Boolean(d?.available);
  const weeklyOn = Boolean(d?.kinds.includes("weekly_review"));
  return (
    <>
      <div className="set-row">
        <div className="lab">{t(copy.lead)}</div>
        <select className="field" aria-label={t(copy.lead)} value={r.leadMinutes} onChange={(e) => remind({ leadMinutes: Number(e.target.value) })}>
          {[...new Set([...LEAD_CHOICES, r.leadMinutes])].sort((a, b) => a - b).map((m) => (
            <option key={m} value={m}>{m ? dur(m) : t(copy.atStart)}</option>
          ))}
        </select>
      </div>
      <div className="set-row">
        <div className="lab">{t(copy.closeDay)}</div>
        <TimeSelect label={t(copy.closeDay)} value={d?.reviewMinute} disabled={!phoneReady} onChange={(reviewMinute) => deliver({ reviewMinute })} />
      </div>
      <div className="set-row">
        <div className="lab">{t(copy.weekly)}</div>
        {/* "Off" is a choice of day: the nudge needs a day and a time to exist. */}
        <select className="field" aria-label={t(copy.weeklyDay)} disabled={!phoneReady} value={d && weeklyOn ? d.weeklyDay : OFF}
          onChange={(e) => d && deliver(e.target.value === OFF
            ? { kinds: setKind(d.kinds, "weekly_review", false) }
            : { kinds: setKind(d.kinds, "weekly_review", true), weeklyDay: Number(e.target.value) })}>
          <option value={OFF}>{t(copy.weeklyOff)}</option>
          {WEEKDAYS.map((_, day) => <option key={day} value={day}>{weekdayLabel(day, "short")}</option>)}
        </select>
        <TimeSelect label={t(copy.weeklyTime)} value={d?.weeklyMinute} disabled={!phoneReady || !weeklyOn} onChange={(weeklyMinute) => deliver({ weeklyMinute })} />
      </div>
      <div className="set-row">
        <div className="lab">{t(copy.machine)}<small>{t(copy.machineHint)}</small></div>
        <Switch on={Boolean(d?.kinds.includes("activity_finished"))} label={t(copy.machine)} disabled={!phoneReady} onChange={(on) => d && deliver({ kinds: setKind(d.kinds, "activity_finished", on) })} />
      </div>
      <div className="set-row">
        <div className="lab">{t(copy.quiet)}</div>
        <TimeSelect label={t(copy.quietFrom)} value={r.quietStartMinutes} onChange={(quietStartMinutes) => remind({ quietStartMinutes })} />
        <TimeSelect label={t(copy.quietUntil)} value={r.quietEndMinutes} onChange={(quietEndMinutes) => remind({ quietEndMinutes })} />
      </div>
      <div className="set-row">
        <div className="lab">{t(copy.phone)}<small>{t(phoneReady ? copy.phoneHint : copy.phoneUnavailable)}</small></div>
        <Switch on={Boolean(d && phoneOn(d.kinds))} label={t(copy.phone)} disabled={!phoneReady} onChange={(on) => d && deliver({ kinds: setPhone(d.kinds, on) })} />
      </div>
    </>
  );
}
