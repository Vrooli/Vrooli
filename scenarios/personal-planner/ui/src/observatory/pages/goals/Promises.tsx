import { Fragment, useState, type CSSProperties } from "react";
import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import { useResolveUpstream, type PromiseLine, type PromiseView, type Upstream } from "../../data/goals";
import { reasonOf } from "../../data/rpcErrors";
import { monthDay } from "../../model/format";
import type { FinishedGoal } from "../../model/goals";
import { useToast } from "../../state/toast";
import { Chip } from "../../ui/bits";
import { useDiff } from "./words";

const copy = strings.observatory.goals;
const stagger = (i: number, extra: CSSProperties = {}): CSSProperties => ({ ["--i" as string]: i, ...extra });
const TITLE: CSSProperties = { fontWeight: 600, flex: 1 };
const UPSTREAM_ROW: CSSProperties = { marginTop: 10, padding: "9px 11px", borderRadius: 11, background: "color-mix(in srgb,var(--warning) 10%,transparent)", fontSize: 13 };

function useHistoryLine() {
  const { t } = useTranslation();
  return (h: PromiseLine) => {
    const on = monthDay(h.on);
    const due = monthDay(h.due);
    switch (h.kind) {
      case "promised": return t(copy.history.promised, { on, due });
      case "accepted": return t(copy.history.accepted, { on, due });
      case "kept": return t(copy.history.kept, { on, due });
      case "moved": return h.reason ? t(copy.history.moved, { on, due, reason: h.reason }) : t(copy.history.movedPlain, { on, due });
    }
  };
}

function useUpstreamWords() {
  const { t } = useTranslation();
  return (u: Upstream) => (u.kind === "changed" && u.date ? t(copy.upstream.changed, { date: monthDay(u.date) }) : t(u.kind === "withdrawn" ? copy.upstream.withdrawn : copy.upstream.omitted));
}

const STATUS = { onTrack: ["ok", copy.status.onTrack], revised: ["warn", copy.promiseStatus.revised], sourceChanged: ["warn", copy.promiseStatus.sourceChanged] } as const;

function History({ lines }: { lines: readonly PromiseLine[] }) {
  const line = useHistoryLine();
  return <div className="hist">{lines.map((h, i) => <Fragment key={i}>{i ? <br /> : null}{line(h)}</Fragment>)}</div>;
}

/** Accept Portfolio's date or keep the promised one; both answer "Source changed". */
function useUpstreamAnswer(promise: PromiseView) {
  const { t } = useTranslation();
  const toast = useToast();
  const resolve = useResolveUpstream();
  const [busy, setBusy] = useState(false);
  const answer = (choice: "accept" | "keep") => {
    setBusy(true);
    resolve(promise, choice)
      .then(() => toast(t(choice === "accept" ? copy.upstream.accepted : copy.upstream.kept, { title: promise.title }), { ms: 3000 }))
      .catch((error: unknown) => toast(t(copy.failed, { message: reasonOf(error) })))
      .finally(() => setBusy(false));
  };
  return { answer, busy, canAccept: promise.upstream?.kind === "changed" };
}

/** A promise to a person, as on the Goals page (v4 `promises` cards). */
export function PromiseCard({ promise: p, index }: { promise: PromiseView; index: number }) {
  const { t } = useTranslation();
  const upstreamWords = useUpstreamWords();
  const { answer, busy, canAccept } = useUpstreamAnswer(p);
  const [tone, label] = STATUS[p.status];
  return (
    <div className="card rise" style={stagger(index, { padding: "14px 16px" })}>
      <div className="row"><b style={TITLE}>{p.title}</b><Chip tone={tone}>{t(label)}</Chip></div>
      <div className="muted" style={{ fontSize: 13, marginTop: 4 }}>{p.due ? t(copy.promiseTo, { to: p.to, date: monthDay(p.due) }) : t(copy.promiseToOpen, { to: p.to })}</div>
      {p.upstream ? (
        <div className="row" style={UPSTREAM_ROW}>
          <span style={{ flex: 1 }}>{upstreamWords(p.upstream)}</span>
          {canAccept ? <button type="button" className="tbtn" disabled={busy} onClick={() => answer("accept")}>{t(copy.upstream.acceptDate)}</button> : null}
          <button type="button" className="tbtn" disabled={busy} onClick={() => answer("keep")}>{t(copy.upstream.keepMine)}</button>
        </div>
      ) : null}
      <History lines={p.history} />
    </div>
  );
}

/** A promise inside a goal's detail (v4 detail "Promises" card rows). */
export function PromiseRow({ promise: p }: { promise: PromiseView }) {
  const { t } = useTranslation();
  const upstreamWords = useUpstreamWords();
  const { answer, busy, canAccept } = useUpstreamAnswer(p);
  const [tone, label] = STATUS[p.status];
  return (
    <div style={{ marginTop: 10 }}>
      <b style={{ fontWeight: 600 }}>{p.title}</b> <Chip tone={tone}>{t(label)}</Chip>
      <History lines={p.history} />
      {p.upstream ? (
        <div className="row" style={{ marginTop: 8, fontSize: 13 }}>
          <Chip tone="warn">{upstreamWords(p.upstream)}</Chip>
          {canAccept ? <button type="button" className="tbtn" disabled={busy} onClick={() => answer("accept")}>{t(copy.upstream.accept)}</button> : null}
          <button type="button" className="tbtn" disabled={busy} onClick={() => answer("keep")}>{t(copy.upstream.keepMine)}</button>
        </div>
      ) : null}
    </div>
  );
}

/** A finished goal: how it landed against its target, and the lesson. */
export function FinishedCard({ goal: g, index }: { goal: FinishedGoal; index: number }) {
  const { t } = useTranslation();
  const diff = useDiff();
  const when = t(copy.finishedOn, { date: monthDay(g.finished) });
  return (
    <div className="card rise" style={stagger(index, { padding: "14px 16px", opacity: 0.92 })}>
      <div className="row">
        <b style={TITLE}>{g.title}</b>
        {g.varianceDays !== undefined ? <Chip tone={g.varianceDays > 0 ? "warn" : "ok"}>{diff(-g.varianceDays)}</Chip> : null}
      </div>
      <div className="muted" style={{ fontSize: 13, marginTop: 4 }}>{g.lesson ? `${when} · ${g.lesson}` : when}</div>
    </div>
  );
}
