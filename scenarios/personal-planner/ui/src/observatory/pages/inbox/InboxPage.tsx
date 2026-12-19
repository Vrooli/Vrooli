import { useEffect, useRef, useState } from "react";
import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import { useInbox, useInboxPortfolio } from "../../data/inbox";
import { useDayCapacity, useWorkspaceNow } from "../../data/today";
import { monthDay } from "../../model/format";
import { groupInbox, type InboxEntry, type InboxTab, type TriageKey } from "../../model/inbox";
import { addDays } from "../../model/time";
import { useDecide } from "../../overlays/inboxActions";
import { useAppearance } from "../../state/appearance";
import { useOverlays } from "../../state/overlays";
import { usePreferences } from "../../state/preferences";
import { Icon } from "../../ui/Icon";
import { ISeg } from "../../ui/ISeg";
import { LoadError, PageLoading } from "../../ui/states";
import { HandoffCard } from "./Handoff";
import { OneAtATime } from "./OneAtATime";
import { PortfolioLine } from "../../ui/PortfolioLine";
import { InboxRow, Zero } from "./pieces";

const copy = strings.observatory.inbox;
const TABS: readonly InboxTab[] = ["all", "mine", "apps"];
/** A decided row collapses, then its slot closes, then it leaves (v4). */
const COLLAPSE_MS = 200;
const LEAVE_MS = 620;

/** Inbox: everything waiting for a decision, grouped by where it came from. */
export default function InboxPage() {
  const { prefs, update } = usePreferences();
  const list = useInbox();
  const { today } = useWorkspaceNow();
  const capacity = useDayCapacity(today);
  const todayFree = capacity.data ? capacity.data.free : null;
  // An app's handoff link is confirmed first, whatever state the list is in.
  const body = list.isLoading ? <PageLoading />
    : list.error ? <LoadError error={list.error} onRetry={() => void list.refetch()} />
    : prefs.inboxOneAtATime
      ? <OneAtATime entries={list.data ?? []} today={today} todayFree={todayFree} onExit={() => update({ inboxOneAtATime: false })} />
      : <InboxList entries={list.data ?? []} tab={prefs.inboxTab} today={today} />;
  return <><HandoffCard />{body}</>;
}

function InboxList({ entries, tab, today }: { entries: InboxEntry[]; tab: InboxTab; today: string }) {
  const { t } = useTranslation();
  const { update } = usePreferences();
  const { still } = useAppearance();
  const { togglePop } = useOverlays();
  const decide = useDecide();
  const portfolio = useInboxPortfolio();
  const [leaving, setLeaving] = useState<Record<string, "collapse" | "gone">>({});
  const [showSomeday, setShowSomeday] = useState(false);
  const someday = useInbox("someday");
  const timers = useRef<number[]>([]);
  useEffect(() => () => timers.current.forEach((id) => window.clearTimeout(id)), []);

  const onDecide = (e: InboxEntry, action: TriageKey) => {
    const settle = async () => {
      await decide(e, action);
      setLeaving(({ [e.key]: _, ...rest }) => rest);
    };
    if (still) { void settle(); return; }
    setLeaving((l) => ({ ...l, [e.key]: "collapse" }));
    timers.current.push(
      window.setTimeout(() => setLeaving((l) => ({ ...l, [e.key]: "gone" })), COLLAPSE_MS),
      window.setTimeout(() => void settle(), LEAVE_MS),
    );
  };

  let n = 2;
  const groups = groupInbox(entries, tab);
  const somedayEntries = someday.data ?? [];
  return (
    <>
      <div className="ibx-head rise">
        <div style={{ flex: 1, minWidth: 0 }}>
          <div className="kicker">{t(copy.kicker)}</div>
          <h1 className="h-page">{t(copy.title)} <span className="faint" style={{ fontSize: ".55em" }}>{entries.length}</span></h1>
          <div className="sub">{t(copy.sub)}</div>
          <PortfolioLine notice={portfolio} />
        </div>
        <div className="row" style={{ gap: 8, flexWrap: "wrap" }}>
          <ISeg<InboxTab>
            name="ibx"
            text
            label={t(copy.tabs.label)}
            value={tab}
            onChange={(v) => update({ inboxTab: v })}
            options={TABS.map((k) => ({ value: k, content: t(copy.tabs[k]) }))}
          />
          <button type="button" className="btn primary" onClick={() => update({ inboxOneAtATime: true })}><Icon name="hand" size={15} />{t(copy.oneAtATime)}</button>
        </div>
      </div>
      {entries.length ? groups.map((g) => (
        <div key={g.key}>
          <div className="src-h rise" style={{ ["--i" as string]: n++ }}>
            <span className="sw" style={{ background: g.source.color, color: g.source.color }} />
            <span className="label">{g.mine ? t(copy.capturedByYou, { n: g.entries.length }) : t(copy.fromSource, { name: g.source.name, n: g.entries.length })}</span>
            <span className="spacer" />
            {g.mine ? null : (
              <button type="button" className="iconbtn sm bare" data-pop-anchor aria-label={t(copy.sourceOptions, { name: g.source.name })} onClick={(ev) => togglePop(`srcmenu:${g.source.id}`, ev.currentTarget)}>
                <Icon name="more" />
              </button>
            )}
          </div>
          <div>{g.entries.map((e) => <InboxRow key={e.key} e={e} index={n++} today={today} leaving={leaving[e.key]} onDecide={onDecide} />)}</div>
        </div>
      )) : <Zero />}
      <div className="glass legend rise" style={{ ["--i" as string]: n }}>
        <span className="chip">{t(copy.legend.chip, { date: monthDay(addDays(today, 1)) })}</span>
        <span>{t(copy.legend.text)}</span>
      </div>
      {somedayEntries.length ? (
        // D3: Someday is durable and kept out of the Inbox; it is one quiet tap away here.
        <div style={{ marginTop: 14 }}>
          <button type="button" className="link faint" onClick={() => setShowSomeday((v) => !v)}>
            {showSomeday ? t(copy.someday.hide) : t(copy.someday.show, { n: somedayEntries.length })}
          </button>
          {showSomeday ? (
            <div style={{ marginTop: 8 }}>
              {somedayEntries.map((e, i) => <InboxRow key={e.key} e={e} index={i} today={today} leaving={leaving[e.key]} onDecide={onDecide} />)}
            </div>
          ) : null}
        </div>
      ) : null}
    </>
  );
}
