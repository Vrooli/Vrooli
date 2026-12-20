import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import { useFocusSession } from "../../data/focus";
import { useReminders } from "../../data/settings";
import { closeDayMinute } from "../../model/reminders";
import { useTodayView, type TodayView } from "../../data/today";
import { dayLong } from "../../model/format";
import { hm } from "../../model/time";
import { agendaHours, greetingOf, nextUp } from "../../model/today";
import { PAGES } from "../../shell/nav";
import { useAppearance } from "../../state/appearance";
import { useOverlays } from "../../state/overlays";
import { Icon } from "../../ui/Icon";
import { ISeg } from "../../ui/ISeg";
import { LoadError, PageLoading } from "../../ui/states";
import { Agenda } from "./Agenda";
import { PortfolioLine } from "../../ui/PortfolioLine";
import { FitCard } from "./FitCard";
import { NowCard } from "./NowCard";
import { TodayList } from "./TodayList";

const copy = strings.observatory.today;
type PhoneView = "list" | "agenda";

/** Today (layout A): how the day fits, what is happening now, the list, and the day on a time line. */
export default function TodayPage() {
  const { focus } = useFocusSession();
  const view = useTodayView(focus?.workItemId);
  const { device } = useAppearance();
  if (view.loading) return <PageLoading />;
  if (view.error) return <LoadError error={view.error} onRetry={view.retry} />;
  return device === "phone" ? <PhoneToday view={view} /> : <DesktopToday view={view} />;
}

function Head({ view, phone }: { view: TodayView; phone: boolean }) {
  const { t } = useTranslation();
  const { openDrawer } = useOverlays();
  return (
    <div className="today-head rise">
      <div style={{ flex: 1, minWidth: 0 }}>
        <div className="kicker">{t(copy.kicker, { greeting: t(copy.greeting[greetingOf(view.now)]), time: hm(view.now) })}</div>
        <h1 className="h-date">{dayLong(view.today)}</h1>
        <PortfolioLine notice={view.portfolio} />
      </div>
      {phone ? null : (
        <div className="row" style={{ gap: 8 }}>
          {view.soon ? (
            <button type="button" className="tbtn" onClick={() => view.soon && openDrawer({ kind: "event", id: view.soon.id })}>
              <Icon name="cpu" size={13} />{t(copy.soon, { title: view.soon.title, time: hm(view.soon.start) })}
            </button>
          ) : null}
        </div>
      )}
    </div>
  );
}

function DayAgenda({ view }: { view: TodayView }) {
  const [startHour, endHour] = view.fit ? agendaHours(view.fit) : [8, 19];
  return <Agenda startHour={startHour} endHour={endHour} blocks={view.agenda} freeIntervals={view.day?.freeIntervals ?? []} now={view.now} />;
}

const revisionOf = (view: TodayView) => (id: string) => view.records.get(id)?.revision ?? 0n;

function DesktopToday({ view }: { view: TodayView }) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const { data: reminders } = useReminders();
  const closeAt = reminders && closeDayMinute(reminders.settings);
  return (
    <>
      <Head view={view} phone={false} />
      <div className="today-grid">
        <div>
          {view.fit ? <FitCard fit={view.fit} now={view.now} /> : null}
          <div style={{ marginTop: 14 }}><NowCard next={nextUp(view.groups.scheduled, view.now)} now={view.now} /></div>
          <div className="glass listcard rise" style={{ ["--i" as string]: 3 }}>
            <TodayList groups={view.groups} revisionOf={revisionOf(view)} now={view.now} />
          </div>
          <div className="glass closenudge rise" style={{ ["--i" as string]: 12 }}>
            <span className="ic"><Icon name="review" size={18} /></span>
            <div style={{ flex: 1 }}>
              <b style={{ fontWeight: 600 }}>{t(copy.close.title)}</b>
              <div className="muted" style={{ fontSize: 13 }}>
                {closeAt !== undefined ? t(copy.close.body, { time: hm(closeAt) }) : t(copy.close.bodyNoTime)}
              </div>
            </div>
            <button type="button" className="btn sm" onClick={() => void navigate(PAGES.review.path)}>{t(copy.close.start)}</button>
          </div>
        </div>
        <div className="glass agenda-card rise" style={{ ["--i" as string]: 3 }}>
          <div className="row" style={{ padding: "0 16px 6px" }}>
            <span className="label">{t(copy.agenda.yourDay)}</span>
            <span className="spacer" />
            <button type="button" className="link" onClick={() => void navigate(PAGES.calendar.path)}>{t(copy.agenda.openCalendar)} <Icon name="arrowr" size={12} /></button>
          </div>
          <DayAgenda view={view} />
        </div>
      </div>
    </>
  );
}

function PhoneToday({ view }: { view: TodayView }) {
  const { t } = useTranslation();
  const [mode, setMode] = useState<PhoneView>("list");
  return (
    <>
      <Head view={view} phone />
      {view.fit ? <FitCard fit={view.fit} now={view.now} /> : null}
      <div style={{ marginTop: 12 }}><NowCard next={nextUp(view.groups.scheduled, view.now)} now={view.now} /></div>
      <div style={{ marginTop: 14 }}>
        <ISeg<PhoneView>
          name="today-phone"
          text
          label={t(copy.phone.label)}
          value={mode}
          onChange={setMode}
          options={[{ value: "list", content: t(copy.phone.list) }, { value: "agenda", content: t(copy.phone.agenda) }]}
        />
      </div>
      {mode === "list" ? (
        <div className="glass listcard"><TodayList groups={view.groups} revisionOf={revisionOf(view)} now={view.now} /></div>
      ) : (
        <div className="glass agenda-card" style={{ marginTop: 12 }}><DayAgenda view={view} /></div>
      )}
    </>
  );
}
