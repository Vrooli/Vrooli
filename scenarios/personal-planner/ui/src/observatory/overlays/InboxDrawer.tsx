import { useState } from "react";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { useInbox, useMovePreview, useMoveSuggestion, useSetSourceEstimate } from "../data/inbox";
import { useDraftGuard } from "../data/liveChanges";
import { useDayCapacity, useWorkspaceNow } from "../data/today";
import { DEFAULT_ESTIMATE, ESTIMATE_RANGE, estimateTick } from "../model/estimate";
import { dayShort, dur, monthDay } from "../model/format";
import { dayChipOf, decisionsOf, isAnswer, needsEstimate, suggestTriage, TRIAGE, type InboxEntry, type PlanBlock, type TriageKey } from "../model/inbox";
import { wallMinute } from "../model/nutritionHandoff";
import { hm, type IsoDate } from "../model/time";
import { useDecisionLabel, useLeadText, whenOf, WhyText } from "../pages/inbox/pieces";
import { LinkedText } from "../ui/LinkedText";
import { useOverlays } from "../state/overlays";
import { useToast } from "../state/toast";
import { SourceChip } from "../ui/bits";
import { Drawer } from "../ui/Drawer";
import { Icon } from "../ui/Icon";
import { Morph } from "../ui/Morph";
import { Slider } from "../ui/Slider";
import { useDecide } from "./inboxActions";
import { Rich } from "./Rich";

const copy = strings.observatory.inbox;

/** "Tue, Dec 22 · 13:00–14:00": a booked block. */
const blockText = (date: IsoDate, start: number, minutes: number) => `${dayShort(date)} · ${hm(start)}–${hm(start + minutes)}`;

/** One Inbox item: where it came from, the suggested decision, and every decision it allows. */
export function InboxDrawer({ id, closing }: { id: string; closing: boolean }) {
  const { t } = useTranslation();
  const { closeDrawer, togglePop } = useOverlays();
  const waiting = useInbox();
  const someday = useInbox("someday");
  const { today } = useWorkspaceNow();
  const capacity = useDayCapacity(today);
  const leadOf = useLeadText();
  const label = useDecisionLabel();
  const decide = useDecide();
  const e = waiting.data?.find((x) => x.key === id) ?? someday.data?.find((x) => x.key === id);
  if (!e) return <Drawer label={t(copy.title)} closing={closing} onClose={closeDrawer}>{null}</Drawer>;
  const s = suggestTriage(e, today, capacity.data ? capacity.data.free : null);
  const when = whenOf(e);
  const chip = dayChipOf(e, today);
  const run = (k: TriageKey, el: HTMLElement) => {
    if (k === "goal") { togglePop(`goalpick:inbox|${e.key}`, el); return; }
    closeDrawer();
    void decide(e, k);
  };
  return (
    <Drawer label={t(copy.title)} closing={closing} onClose={closeDrawer} head={<SourceChip color={e.source.color} label={e.source.name} />}>
      <div className="dt">{e.title}</div>
      <div className="muted"><LinkedText text={leadOf(e, today)} /></div>
      {/* An app's note says what finishing means (or the Portfolio action); your own note is already the lead. */}
      {!e.mine && e.note ? <div className="faint" style={{ fontSize: 13.5, marginTop: 4 }}><LinkedText text={e.note} /></div> : null}
      {e.change?.reason ? <div className="faint" style={{ fontSize: 13.5, marginTop: 4 }}><LinkedText text={t(copy.change.said, { name: e.source.name, reason: e.change.reason })} /></div> : null}
      {e.change?.baselineAccepted ? <div className="faint" style={{ fontSize: 13.5, marginTop: 4 }}>{t(copy.change.baseline, { name: e.source.name })}</div> : null}
      {s ? (
        <div className="focusbox" style={{ gridTemplateColumns: "1fr", borderColor: "color-mix(in srgb,var(--success) 35%,var(--border))", background: "color-mix(in srgb,var(--success) 7%,transparent)" }}>
          <div>
            <span style={{ color: "var(--success)", fontWeight: 700 }}>{t(copy.stack.suggested, { action: label(e, s.action) })}</span>
            <div className="muted" style={{ fontSize: 13.5, marginTop: 2 }}><WhyText s={s} /></div>
          </div>
        </div>
      ) : null}
      <div className="dacts">
        {decisionsOf(e, "menu").map((k) => (
          <button
            type="button"
            key={k}
            className={`btn${s?.action === k ? " primary" : ""}`}
            disabled={!e.allowed.includes(k)}
            title={e.allowed.includes(k) ? undefined : t(copy.notAllowed)}
            data-pop-anchor={k === "goal" ? true : undefined}
            onClick={(ev) => run(k, ev.currentTarget)}
          >
            <Icon name={TRIAGE[k].icon} size={14} />{label(e, k)}
          </button>
        ))}
      </div>
      {e.review ? (
        <div className="field-row"><span>{t(copy.review.held)}</span><span>{blockText(e.review.date, e.review.start, e.review.minutes)}</span></div>
      ) : null}
      {chip && !isAnswer(e) ? (
        <div className="field-row">
          <span>{t(copy.drawer.date)}</span>
          <span>{when || t(copy.chip[chip.kind], { date: monthDay(chip.date) })}</span>
        </div>
      ) : null}
      {e.estimate && !isAnswer(e) ? <div className="field-row"><span>{t(copy.drawer.about)}</span><span>{dur(e.estimate)}</span></div> : null}
      {needsEstimate(e) ? <SourceEstimate e={e} /> : null}
      {e.change ? <ChangeDetail e={e} /> : null}
      {e.openUrl ? (
        // Where the item is owned (Portfolio, Content Desk, …): its details live there.
        <div className="field-row">
          <span>{t(copy.drawer.from)}</span>
          <span>
            {e.source.name}
            <a className="link" style={{ marginInlineStart: 6 }} href={e.openUrl} target="_blank" rel="noopener noreferrer">
              {t(copy.menu.open, { name: e.source.name })} <Icon name="arrowr" size={11} />
            </a>
          </span>
        </div>
      ) : null}
    </Drawer>
  );
}

/**
 * What a Portfolio change touches: the promises that follow it and the
 * booked blocks that now land past it, each movable on its own.
 */
function ChangeDetail({ e }: { e: InboxEntry }) {
  const { t } = useTranslation();
  const [moving, setMoving] = useState<string | null>(null);
  const c = e.change;
  if (!c) return null;
  const canMove = e.allowed.includes("move");
  return (
    <>
      {c.promises.length ? (
        <>
          <div className="sect-h"><span className="label">{t(copy.change.promises)}</span></div>
          <div className="steps2">
            {c.promises.map((p) => (
              <div key={p.id} className="item" style={{ cursor: "default" }}>
                <Icon name="flag" size={14} style={{ color: "var(--muted)" }} />
                <div className="tt">
                  <span className="ti">{p.result}</span>
                  {p.date ? <div className="meta"><span className="chip">{t(copy.change.promised, { date: monthDay(p.date) })}</span></div> : null}
                </div>
              </div>
            ))}
          </div>
        </>
      ) : null}
      {c.affected.length ? (
        <>
          <div className="sect-h"><span className="label">{t(c.kind === "changed" ? copy.change.affected : copy.change.affectedWithdrawn)}</span></div>
          <div className="steps2">
            {c.affected.map((b) => (
              <div key={b.allocationId}>
                <div className="item" style={{ cursor: "default", gridTemplateColumns: "auto 1fr auto" }}>
                  <Icon name="clock" size={14} style={{ color: "var(--muted)" }} />
                  <div className="tt">
                    <span className="ti">{b.title}</span>
                    <div className="meta"><span className="chip warn">{blockText(b.date, b.start, b.minutes)}</span></div>
                  </div>
                  {canMove ? (
                    <button type="button" className="btn sm" aria-expanded={moving === b.allocationId} onClick={() => setMoving((m) => (m === b.allocationId ? null : b.allocationId))}>
                      <Icon name={TRIAGE.move.icon} size={13} />{t(copy.action.move)}
                    </button>
                  ) : null}
                </div>
                {moving === b.allocationId ? <MoveForm e={e} block={b} notAfter={c.after} onDone={() => setMoving(null)} /> : null}
              </div>
            ))}
          </div>
        </>
      ) : null}
    </>
  );
}

/**
 * Moves one booked block: starts at the engine's first open time (by the new
 * target), checks every choice on the server, and applies only a move that
 * fits.
 */
function MoveForm({ e, block, notAfter, onDone }: { e: InboxEntry; block: PlanBlock; notAfter?: IsoDate; onDone: () => void }) {
  const { t } = useTranslation();
  const decide = useDecide();
  const suggestion = useMoveSuggestion(block, notAfter);
  const [chosen, setChosen] = useState<{ date: IsoDate; start: number } | null>(null);
  const [busy, setBusy] = useState(false);
  useDraftGuard(chosen !== null || busy);
  const to = chosen ?? (suggestion.isFetched ? suggestion.data ?? { date: block.date, start: block.start } : null);
  const preview = useMovePreview(e, block, to);
  const result = preview.data;
  const apply = async () => {
    if (!result?.feasible) return;
    setBusy(true);
    const done = await decide(e, "move", { move: result.proposal });
    setBusy(false);
    if (done) onDone();
  };
  return (
    <div className="field-row" style={{ gridTemplateColumns: "1fr", paddingInline: 6 }}>
      <div className="row" style={{ gap: 8, flexWrap: "wrap" }}>
        <input
          className="field" type="date" aria-label={t(copy.move.day)} value={to?.date ?? ""} disabled={!to}
          onChange={(ev) => { if (to && ev.target.value) setChosen({ ...to, date: ev.target.value }); }}
        />
        <input
          className="field" type="time" aria-label={t(copy.move.time)} value={to ? hm(to.start) : ""} disabled={!to}
          onChange={(ev) => { const start = wallMinute(ev.target.value); if (to && start !== null) setChosen({ ...to, start }); }}
        />
      </div>
      <div className="row" style={{ gap: 8, justifyContent: "space-between", flexWrap: "wrap" }}>
        <span className="muted" style={{ fontSize: 13 }} role="status">
          {!result || preview.isFetching ? t(copy.move.checking)
            : result.feasible ? t(copy.move.fits, { when: blockText(result.proposal.date, result.proposal.start, result.minutes) })
            : t(copy.move.blocked, { reason: result.reason })}
        </span>
        <span className="row" style={{ gap: 6 }}>
          <button type="button" className="btn ghost sm" onClick={onDone}>{t(copy.move.cancel)}</button>
          <button type="button" className="btn primary sm" disabled={!result?.feasible || preview.isFetching || busy} onClick={() => void apply()}>{t(copy.move.confirm)}</button>
        </span>
      </div>
    </div>
  );
}

/**
 * Your estimate for an app's request or owner work that did not say how long
 * it takes. Until there is one the item can only wait or go; with it, it can
 * be placed. Laid out like the task drawer's estimate row.
 */
function SourceEstimate({ e }: { e: InboxEntry }) {
  const { t } = useTranslation();
  const toast = useToast();
  const save = useSetSourceEstimate();
  const [minutes, setMinutes] = useState(DEFAULT_ESTIMATE);
  useDraftGuard(minutes !== DEFAULT_ESTIMATE || save.isPending);
  const commit = () => save.mutate({ e, minutes }, {
    onSuccess: ({ undo }) => toast(<Rich k={copy.estimate.saved} values={{ title: e.title, d: dur(minutes) }} />, {
      undo: undo ? () => { undo().catch(() => toast(t(copy.estimate.failed))); } : undefined,
    }),
    onError: () => toast(t(copy.estimate.failed)),
  });
  return (
    <div className="field-row" style={{ alignItems: "start" }}>
      <span style={{ paddingTop: 6 }}>{t(copy.estimate.label)}</span>
      <div style={{ flex: 1 }}>
        <div className="muted" style={{ fontSize: 13 }}>{t(copy.estimate.unknown, { app: e.source.name })}</div>
        <div className="row" style={{ justifyContent: "space-between", alignItems: "baseline", marginTop: 6 }}>
          <Morph text={dur(minutes)} style={{ fontFamily: "var(--serif)", fontWeight: 400, fontSize: 21 }} />
          <button type="button" className="btn primary sm" disabled={save.isPending} onClick={commit}>{t(copy.estimate.save, { d: dur(minutes) })}</button>
        </div>
        <Slider spec={{ ...ESTIMATE_RANGE, format: dur, label: t(copy.estimate.label), tickLabel: estimateTick }} value={minutes} onChange={setMinutes} />
      </div>
    </div>
  );
}
