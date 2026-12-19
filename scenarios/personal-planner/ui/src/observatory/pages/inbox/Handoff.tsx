import { useState } from "react";
import { useLocation, useNavigate } from "react-router-dom";
import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import { failureOf, sourceRecordOf, useHandoffCommands, useSourceRecords } from "../../data/handoff";
import { appSourceId, useSourceRefs } from "../../data/sources";
import { dayShort, dur } from "../../model/format";
import { alreadyDelivered, outcomeOf, parseHandoff, recordFor, type Delivery, type HandoffOutcome } from "../../model/handoff";
import { hm } from "../../model/time";
import { SourceChip } from "../../ui/bits";
import { Icon } from "../../ui/Icon";

const copy = strings.observatory.inbox.handoff;

/** "Tue, Dec 22 · 13:00 · 45 min" for a held time. */
const heldWhen = (o: { date: string; start: number; minutes: number }) => `${dayShort(o.date)} · ${hm(o.start)} · ${dur(o.minutes)}`;

/**
 * An app's handoff link, confirmed on one card above the Inbox. Accepting
 * delivers it; the item then waits in the Inbox with the decisions it allows.
 * Closing drops the link from the address, so a reload shows the Inbox.
 */
export function HandoffCard() {
  const { search, hash } = useLocation();
  const navigate = useNavigate();
  const handoff = parseHandoff(search, hash);
  if (handoff.status === "none") return null;
  const close = () => void navigate("/inbox", { replace: true });
  return handoff.status === "invalid"
    ? <Problem source={handoff.source} problem={handoff.problem} onClose={close} />
    : <Confirm delivery={handoff.delivery} onClose={close} />;
}

function useAppName(source: string) {
  const { t } = useTranslation();
  const ref = useSourceRefs()(appSourceId(source));
  const named = source in copy.app ? copy.app[source as keyof typeof copy.app] : copy.app.other;
  return { app: t(named), ref };
}

function Card({ source, kicker, children }: { source: string; kicker: string; children: React.ReactNode }) {
  const { ref } = useAppName(source);
  return (
    <section className="glass strong handoff rise" aria-live="polite">
      <div className="row" style={{ gap: 8 }}>
        {/* The source chip names the app, as on every Inbox card; the kicker stands in when the app has no calendar source. */}
        {ref ? <SourceChip color={ref.color} label={ref.name} /> : <span className="kicker">{kicker}</span>}
      </div>
      {children}
    </section>
  );
}

function Problem({ source, problem, onClose }: { source: string; problem: keyof typeof copy.problem; onClose: () => void }) {
  const { t } = useTranslation();
  const { app } = useAppName(source);
  return (
    <Card source={source} kicker={t(copy.kicker, { app })}>
      <div className="ot">{t(copy.problemTitle)}</div>
      <p className="muted" role="alert">{t(copy.problem[problem], { app })}</p>
      <div className="dacts"><button type="button" className="btn" onClick={onClose}>{t(copy.close)}</button></div>
    </Card>
  );
}

function Confirm({ delivery: d, onClose }: { delivery: Delivery; onClose: () => void }) {
  const { t } = useTranslation();
  const { app } = useAppName(d.source);
  const records = useSourceRecords(d.source, true);
  const { deliver, release } = useHandoffCommands(d.source);
  const prior = records.data ? recordFor(d, records.data) : undefined;
  // A withdrawal carries no title, and the stored copy loses it once removed; keep the one shown when accepting.
  const [shownTitle, setShownTitle] = useState<string>();
  const title = shownTitle ?? d.title ?? prior?.title ?? t(copy.thisItem);
  const outcome: HandoffOutcome | null = release.isSuccess
    ? { kind: "removed" }
    : deliver.data ? outcomeOf(d, sourceRecordOf(deliver.data)) : records.data ? alreadyDelivered(d, records.data) : null;
  const failed = deliver.error ?? release.error;
  const busy = deliver.isPending || release.isPending;

  return (
    <Card source={d.source} kicker={t(copy.kicker, { app })}>
      <div className="muted" style={{ fontSize: 14, marginTop: 10 }}>{t(d.removed ? copy.removedBy : copy.wantsToAdd, { app })}</div>
      <div className="ot">{title}</div>
      {!d.removed && (d.minutes || d.date) ? (
        <div className="meta row" style={{ gap: 6 }}>
          {d.minutes ? <span className="chip">{t(copy.about, { d: dur(d.minutes) })}</span> : null}
          {d.date ? <span className="chip">{t(copy.forDay, { date: dayShort(d.date) })}</span> : null}
        </div>
      ) : null}
      {outcome ? <Outcome outcome={outcome} app={app} /> : null}
      {failed ? <p className="handoff-problem" role="alert">{t(copy.failure[failureOf(failed)], { app })}</p> : null}
      <div className="dacts">
        {outcome?.kind === "removedHeld" ? (
          <button type="button" className="btn primary" disabled={busy} onClick={() => release.mutate({ id: outcome.id, revision: outcome.revision })}>
            <Icon name="trash" size={14} />{t(copy.freeTime)}
          </button>
        ) : null}
        {outcome ? (
          <button type="button" className={`btn${outcome.kind === "removedHeld" ? "" : " primary"}`} disabled={busy} onClick={onClose}>{t(copy.close)}</button>
        ) : (
          <>
            <button type="button" className="btn primary" disabled={busy || records.isLoading} onClick={() => { setShownTitle(title); deliver.mutate(d); }}>
              <Icon name={d.removed ? "trash" : "inbox"} size={14} />{t(d.removed ? copy.acceptRemoval : copy.accept)}
            </button>
            <button type="button" className="btn" disabled={busy} onClick={onClose}>{t(copy.notNow)}</button>
          </>
        )}
      </div>
    </Card>
  );
}

function Outcome({ outcome: o, app }: { outcome: HandoffOutcome; app: string }) {
  const { t } = useTranslation();
  const line = o.kind === "scheduled" || o.kind === "removedHeld"
    ? t(copy.outcome[o.kind], { app, when: heldWhen(o) })
    : t(copy.outcome[o.kind], { app });
  return <div className="sugg" role="status">{line}</div>;
}
