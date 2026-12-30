import { useEffect, useState, type FormEvent } from "react";
import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import { useDraftGuard } from "../../data/liveChanges";
import { useChangeTimeOff, useSaveWeek, useWorkingHours, useWorkspaceProfile, type TimeOff, type TimeOffKind } from "../../data/settings";
import { useWorkspaceNow } from "../../data/today";
import { isConflict, reasonOf } from "../../data/rpcErrors";
import { dayShort } from "../../model/format";
import type { WeekHours } from "../../model/hours";
import { hm, isoOf, weekdayIndex } from "../../model/time";
import { useAppearance } from "../../state/appearance";
import { useToast } from "../../state/toast";
import { Icon } from "../../ui/Icon";
import { LoadError, PageLoading } from "../../ui/states";
import { HoursEditor } from "./HoursEditor";
import { TimeSelect } from "./TimeSelect";
import type { PaneProps } from "./SettingsPage";

const copy = strings.observatory.settings.hours;

export function HoursPane({ open }: PaneProps) {
  const { t } = useTranslation();
  const toast = useToast();
  const hours = useWorkingHours();
  const profile = useWorkspaceProfile();
  const save = useSaveWeek();
  const removeTimeOff = useChangeTimeOff();
  const { device, sky, still } = useAppearance();
  const { today, now } = useWorkspaceNow();
  // The week as last committed here, shown until the server has caught up.
  const [draft, setDraft] = useState<WeekHours | null>(null);
  useDraftGuard(draft !== null);
  useEffect(() => { if (!save.isPending) setDraft(null); }, [save.isPending]);

  if (hours.isPending) return <PageLoading />;
  if (hours.isError) return <LoadError error={hours.error} onRetry={() => void hours.refetch()} />;

  const commit = (week: WeekHours) => {
    setDraft(week);
    save.mutate(week, {
      onError: (error) => toast(isConflict(error) ? t(copy.changedElsewhere) : t(copy.saveFailed, { message: reasonOf(error) })),
    });
  };
  return (
    <>
      <HoursEditor
        week={draft ?? hours.data.week}
        bufferMinutes={profile.data?.bufferMinutes ?? 0}
        todayIndex={weekdayIndex(today)}
        now={now}
        sunrise={sky.rise}
        sunset={sky.set}
        phone={device === "phone"}
        still={still}
        onCommit={commit}
      />
      <div className="set-row" style={{ marginTop: 8 }}>
        <div className="lab">{t(copy.timeOff)}<small>{t(copy.timeOffHint)}</small></div>
        <button type="button" className="btn sm" onClick={() => open("timeOff")}><Icon name="plus" size={13} />{t(copy.add)}</button>
      </div>
      {hours.data.timeOff.map((off) => (
        <div className="set-row" key={off.id}>
          <div className="lab">{dayShort(off.date)}<TimeOffLine off={off} /></div>
          <button
            type="button"
            className="btn sm ghost"
            disabled={removeTimeOff.isPending}
            aria-label={t(copy.removeLabel, { date: dayShort(off.date) })}
            onClick={() => removeTimeOff.mutate({ remove: off.id }, {
              onSuccess: () => toast(t(copy.timeOffRemoved)),
              onError: (error) => toast(t(copy.saveFailed, { message: reasonOf(error) })),
            })}
          >
            {t(copy.remove)}
          </button>
        </div>
      ))}
    </>
  );
}

/** "Protected · 12:00–13:00 · Lunch" */
function TimeOffLine({ off }: { off: TimeOff }) {
  const { t } = useTranslation();
  const range = off.start === 0 && off.end === 1440 ? t(copy.allDay) : `${hm(off.start)}–${hm(off.end === 1440 ? 0 : off.end)}`;
  const kind = t(off.kind === "extra" ? copy.extra : copy.protectedTime);
  return <small>{[kind, range, off.reason].filter(Boolean).join(" · ")}</small>;
}

/** Adds one day off, protected stretch or extra working stretch. */
export function TimeOffFlow({ onDone }: { onDone: () => void }) {
  const { t } = useTranslation();
  const toast = useToast();
  const change = useChangeTimeOff();
  const [date, setDate] = useState(() => isoOf(new Date()));
  const [allDay, setAllDay] = useState(true);
  const [from, setFrom] = useState(720);
  const [until, setUntil] = useState(780);
  const [kind, setKind] = useState<TimeOffKind>("protected");
  const [reason, setReason] = useState("");
  const start = allDay ? 0 : from;
  const end = allDay ? 1440 : until;
  const valid = Boolean(date) && start < end;

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!valid) return;
    change.mutate({ add: { date, start, end, kind, reason: reason.trim() } }, {
      onSuccess: () => { toast(t(copy.timeOffAdded)); onDone(); },
      onError: (error) => toast(t(copy.saveFailed, { message: reasonOf(error) })),
    });
  };

  return (
    <form onSubmit={submit}>
      <label className="field-row"><span>{t(copy.date)}</span><input className="field" type="date" required value={date} onChange={(e) => setDate(e.target.value)} /></label>
      <div className="field-row">
        <span>{t(copy.kind)}</span>
        <span className="mini-seg" role="radiogroup" aria-label={t(copy.kind)}>
          {(["protected", "extra"] as const).map((k) => (
            <button key={k} type="button" role="radio" aria-checked={kind === k} className={kind === k ? "on" : ""} onClick={() => setKind(k)}>
              {t(k === "extra" ? copy.extra : copy.protectedTime)}
            </button>
          ))}
        </span>
      </div>
      <div className="field-row">
        <span>{t(copy.when)}</span>
        <span className="row" style={{ flexWrap: "wrap" }}>
          <span className="mini-seg" role="radiogroup" aria-label={t(copy.when)}>
            <button type="button" role="radio" aria-checked={allDay} className={allDay ? "on" : ""} onClick={() => setAllDay(true)}>{t(copy.allDay)}</button>
            <button type="button" role="radio" aria-checked={!allDay} className={allDay ? "" : "on"} onClick={() => setAllDay(false)}>{t(copy.partOfDay)}</button>
          </span>
          {allDay ? null : (
            <>
              <TimeSelect label={t(copy.from)} value={from} onChange={setFrom} />
              <TimeSelect label={t(copy.until)} value={until} onChange={setUntil} />
            </>
          )}
        </span>
      </div>
      <label className="field-row"><span>{t(copy.note)}</span><input className="field" maxLength={200} placeholder={t(copy.notePlaceholder)} value={reason} onChange={(e) => setReason(e.target.value)} /></label>
      <p className="muted" style={{ fontSize: 13 }}>{t(kind === "extra" ? copy.extraHint : copy.protectedHint)}</p>
      <button type="submit" className="btn primary" disabled={!valid || change.isPending}>{t(copy.add)}</button>
    </form>
  );
}
