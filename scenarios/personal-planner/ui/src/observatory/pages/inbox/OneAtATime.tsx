import { useEffect, useRef, useState, type PointerEvent as ReactPointerEvent } from "react";
import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import type { Triaged } from "../../data/inbox";
import { dur } from "../../model/format";
import {
  decisionsOf, dragDecision, FLY, isAnswer, stackKey, stackProgress, stampOpacity, suggestTriage, TRIAGE, type InboxEntry, type TriageKey,
} from "../../model/inbox";
import type { IsoDate } from "../../model/time";
import { useDecide } from "../../overlays/inboxActions";
import { useAppearance } from "../../state/appearance";
import { useOverlays } from "../../state/overlays";
import { Icon } from "../../ui/Icon";
import { SourceChip } from "../../ui/bits";
import { AnswerChips, DateChip, useDecisionLabel, useLeadText, whenOf, WhyText, Zero } from "./pieces";
import { LinkedText } from "../../ui/LinkedText";

const copy = strings.observatory.inbox;
/** The card's fly-out animation before the next card takes its place (v4). */
const FLY_MS = 320;
const SPARKS = 26;
const SPARK_MS = 1800;

type Decided = { entry: InboxEntry; action: TriageKey; result: Triaged };

/**
 * One at a time: a card stack you swipe or key through. Right is Today, left
 * Someday, up Schedule; T S G L D and the arrows decide too, and K R A
 * answer a change. Undo last walks back through this session's decisions
 * that can be undone.
 */
export function OneAtATime({ entries, today, todayFree, onExit }: { entries: InboxEntry[]; today: IsoDate; todayFree: number | null; onExit: () => void }) {
  const { t } = useTranslation();
  const { still } = useAppearance();
  const overlays = useOverlays();
  const decide = useDecide();
  const label = useDecisionLabel();
  const [log, setLog] = useState<Decided[]>([]);
  /** Keys decided here that the server list may still show for a moment. */
  const [gone, setGone] = useState<ReadonlySet<string>>(new Set());
  const [flying, setFlying] = useState<TriageKey | null>(null);
  const zero = useRef<HTMLDivElement>(null);
  const goalButton = useRef<HTMLButtonElement>(null);

  const queue = entries.filter((e) => !gone.has(e.key));
  const current = queue[0];
  const progress = stackProgress(queue.length, log.length);

  const run = (action: TriageKey) => {
    if (!current || flying) return;
    if (!current.allowed.includes(action)) return;
    if (action === "goal") {
      if (goalButton.current) overlays.togglePop(`goalpick:inbox|${current.key}`, goalButton.current);
      return;
    }
    const entry = current;
    const finish = async () => {
      setGone((g) => new Set(g).add(entry.key));
      setFlying(null);
      const result = await decide(entry, action);
      if (result) setLog((l) => [...l, { entry, action, result }]);
      else setGone((g) => { const next = new Set(g); next.delete(entry.key); return next; });
    };
    if (still) { void finish(); return; }
    setFlying(action);
    window.setTimeout(() => void finish(), FLY_MS);
  };

  const last = log[log.length - 1];
  const undoLast = async () => {
    const undo = last?.result.undo;
    if (!undo) return;
    setLog((l) => l.slice(0, -1));
    await undo();
    setGone((g) => { const next = new Set(g); next.delete(last.entry.key); return next; });
  };

  // Keys decide the top card while nothing else is open.
  const latest = useRef({ run, overlays, onExit });
  latest.current = { run, overlays, onExit };
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const { run: decideKey, overlays: o, onExit: exit } = latest.current;
      if (e.target instanceof Element && e.target.closest("input,textarea,select,[contenteditable]")) return;
      if (o.palette || o.drawer || o.pop || o.focusOpen || o.sheet) return;
      if (e.key === "Escape") { exit(); return; }
      if (e.metaKey || e.ctrlKey || e.altKey) return;
      const action = stackKey(e.key);
      if (!action) return;
      e.preventDefault();
      decideKey(action);
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, []);

  // A cleared stack celebrates once.
  const celebrated = useRef(false);
  useEffect(() => {
    if (current || !log.length || still || celebrated.current || !zero.current) return;
    celebrated.current = true;
    const z = zero.current;
    const width = z.getBoundingClientRect().width;
    const sparks = Array.from({ length: SPARKS }, () => {
      const s = document.createElement("span");
      const a = Math.random() * Math.PI * 2;
      const d = 60 + Math.random() * 160;
      s.className = "spark";
      s.style.left = `${width / 2}px`;
      s.style.top = "80px";
      s.style.setProperty("--dx", `${Math.cos(a) * d}px`);
      s.style.setProperty("--dy", `${Math.sin(a) * d}px`);
      s.style.animationDelay = `${Math.random() * 0.2}s`;
      z.appendChild(s);
      return s;
    });
    const timer = window.setTimeout(() => sparks.forEach((s) => s.remove()), SPARK_MS);
    return () => window.clearTimeout(timer);
  }, [current, log.length, still]);

  const top = (
    <div className="oat-top rise">
      <button type="button" className="btn ghost sm" onClick={onExit}><Icon name="chevl" size={14} />{t(copy.stack.list)}</button>
      <div className="oat-prog"><span style={{ width: `${progress.pct}%` }} /></div>
      <span className="muted" style={{ fontSize: 13, minWidth: 70, textAlign: "right" }}>{t(copy.stack.progress, { done: progress.done, total: progress.total })}</span>
      {last?.result.undo ? <button type="button" className="iconbtn sm" aria-label={t(copy.stack.undoLast)} onClick={() => void undoLast()}><Icon name="undo" /></button> : null}
    </div>
  );

  if (!current) {
    return (
      <div className="oat">
        {top}
        <div className="glass" style={{ borderRadius: 22, position: "relative", overflow: "hidden" }} id="zero" ref={zero}><Zero /></div>
      </div>
    );
  }

  const suggestion = suggestTriage(current, today, todayFree);
  const rest = queue.slice(1, 3);
  return (
    <div className="oat">
      {top}
      <div className="stack">
        {rest.slice().reverse().map((e, i) => (
          <Card key={e.key} e={e} today={today} todayFree={todayFree} cls={rest.length - 1 - i === 0 ? "back1" : "back2"} />
        ))}
        <Card key={current.key} e={current} today={today} todayFree={todayFree} cls={flying ? `fly-${FLY[flying]}` : ""} top onDrag={run} />
      </div>
      <div className="oat-acts">
        {decisionsOf(current, "stack").map((k) => (
          <button
            type="button"
            key={k}
            ref={k === "goal" ? goalButton : undefined}
            data-pop-anchor={k === "goal" ? true : undefined}
            className={suggestion?.action === k ? "rec" : ""}
            disabled={!current.allowed.includes(k)}
            title={current.allowed.includes(k) ? undefined : t(copy.notAllowed)}
            onClick={() => run(k)}
          >
            <Icon name={TRIAGE[k].icon} size={20} /><span>{label(current, k)}</span><kbd>{TRIAGE[k].letter}</kbd>
          </button>
        ))}
      </div>
      <div className="faint" style={{ textAlign: "center", fontSize: 12.5, marginTop: 12 }}>{t(copy.stack.hint)}</div>
    </div>
  );
}

/** One card. The top card follows the pointer and shows the stamp it would land on. */
function Card({ e, today, todayFree, cls, top, onDrag }: {
  e: InboxEntry;
  today: IsoDate;
  todayFree: number | null;
  cls: string;
  top?: boolean;
  onDrag?: (action: TriageKey) => void;
}) {
  const { t } = useTranslation();
  const leadOf = useLeadText();
  const drag = useRef({ down: false, sx: 0, sy: 0, dx: 0, dy: 0 });
  const suggestion = suggestTriage(e, today, todayFree);
  const when = whenOf(e);
  const lead = leadOf(e, today, false);
  // An answer is not placed, so its card has no swipe stamps.
  const swipes = !isAnswer(e);

  const stamps = (el: HTMLElement, dx: number, dy: number) => {
    const o = stampOpacity(dx, dy);
    for (const k of ["r", "l", "u"] as const) {
      const s = el.querySelector<HTMLElement>(`.stamp.${k}`);
      if (s) s.style.opacity = String(o[k]);
    }
  };
  const handlers = top && swipes ? {
    onPointerDown: (ev: ReactPointerEvent<HTMLDivElement>) => {
      if ((ev.target as Element).closest("button")) return;
      drag.current = { down: true, sx: ev.clientX, sy: ev.clientY, dx: 0, dy: 0 };
      ev.currentTarget.setPointerCapture(ev.pointerId);
      ev.currentTarget.classList.add("dragging");
    },
    onPointerMove: (ev: ReactPointerEvent<HTMLDivElement>) => {
      const d = drag.current;
      if (!d.down) return;
      d.dx = ev.clientX - d.sx;
      d.dy = ev.clientY - d.sy;
      ev.currentTarget.style.transform = `translate(${d.dx}px,${d.dy}px) rotate(${d.dx / 18}deg)`;
      stamps(ev.currentTarget, d.dx, d.dy);
    },
    onPointerUp: (ev: ReactPointerEvent<HTMLDivElement>) => end(ev.currentTarget),
    onPointerCancel: (ev: ReactPointerEvent<HTMLDivElement>) => end(ev.currentTarget),
  } : {};
  function end(el: HTMLDivElement) {
    const d = drag.current;
    if (!d.down) return;
    d.down = false;
    el.classList.remove("dragging");
    const action = dragDecision(d.dx, d.dy);
    if (action && e.allowed.includes(action)) {
      onDrag?.(action);
      return;
    }
    el.style.transform = "";
    stamps(el, 0, 0);
  }

  return (
    <div className={`glass strong ocard${cls ? ` ${cls}` : ""}`} id={top ? "ocard" : undefined} {...handlers}>
      {swipes ? <><span className="stamp r">{t(copy.action.today)}</span><span className="stamp l">{t(copy.action.someday)}</span><span className="stamp u">{t(copy.action.sched)}</span></> : null}
      <div className="row" style={{ gap: 8, flexWrap: "wrap" }}>
        <SourceChip color={e.source.color} label={e.line ? `${e.source.name} · ${e.line}` : e.source.name} />
        <AnswerChips e={e} />
        <DateChip e={e} today={today} />
      </div>
      <div className="ot">{e.title}</div>
      <div className="muted" style={{ fontSize: 14 }}>
        <LinkedText text={lead} />{e.estimate ? t(copy.stack.about, { d: dur(e.estimate) }) : ""}{when ? ` · ${when}` : ""}
      </div>
      {suggestion ? (
        <div className="sugg">
          <span style={{ color: "var(--success)", fontWeight: 700 }}>{t(copy.stack.suggested, { action: t(copy.action[suggestion.action]) })}</span>{" "}
          <span className="muted">· <WhyText s={suggestion} /></span>
        </div>
      ) : null}
    </div>
  );
}
