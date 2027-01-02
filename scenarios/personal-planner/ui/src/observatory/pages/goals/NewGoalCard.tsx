import { useEffect, useRef, useState, type CSSProperties, type FormEvent } from "react";
import { useNavigate } from "react-router-dom";
import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import { useCreateGoal } from "../../data/goals";
import { reasonOf } from "../../data/rpcErrors";
import { nextGoalColor } from "../../model/goals";
import { useToast } from "../../state/toast";
import { Icon } from "../../ui/Icon";

const copy = strings.observatory.goals.create;
/** v4's dashed "New goal" card. */
const CARD: CSSProperties = { display: "grid", placeItems: "center", minHeight: 200, borderStyle: "dashed", background: "transparent", color: "var(--muted)" };
const DEFAULT_PACE_HOURS = 4;
const FIELD: CSSProperties = { width: "100%" };

/**
 * The dashed "New goal" card. v4 opened capture here, which cannot make a
 * goal; the card turns into a short form instead (what, why, target, pace).
 */
export function NewGoalCard({ index, used }: { index: number; used: readonly string[] }) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const style = { ["--i" as string]: index } as CSSProperties;
  if (!open) {
    return (
      <button type="button" className="card goal rise" style={{ ...style, ...CARD }} onClick={() => setOpen(true)}>
        <Icon name="plus" size={22} />
        <span style={{ marginTop: 6 }}>{t(strings.observatory.goals.newGoal)}</span>
      </button>
    );
  }
  return <NewGoalForm style={style} used={used} onClose={() => setOpen(false)} />;
}

function NewGoalForm({ style, used, onClose }: { style: CSSProperties; used: readonly string[]; onClose: () => void }) {
  const { t } = useTranslation();
  const toast = useToast();
  const navigate = useNavigate();
  const create = useCreateGoal();
  const [title, setTitle] = useState("");
  const [why, setWhy] = useState("");
  const [target, setTarget] = useState("");
  const [pace, setPace] = useState(DEFAULT_PACE_HOURS);
  const [busy, setBusy] = useState(false);
  const first = useRef<HTMLInputElement>(null);
  // The owner just asked for the form; put them in its first field.
  useEffect(() => first.current?.focus(), []);

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!title.trim()) return;
    setBusy(true);
    create({ title, why, target: target || undefined, paceMinutes: Math.max(0, pace) * 60, colorToken: nextGoalColor(used) })
      .then((id) => {
        toast(t(copy.created, { title: title.trim() }), { ms: 3000 });
        if (id) void navigate(`/goals/${id}`);
        else onClose();
      })
      .catch((error: unknown) => toast(t(strings.observatory.goals.failed, { message: reasonOf(error) })))
      .finally(() => setBusy(false));
  };

  return (
    <form className="card goal" style={{ ...style, borderStyle: "dashed", cursor: "default", display: "grid", gap: 10 }} onSubmit={submit}>
      <input ref={first} className="field" style={FIELD} required aria-label={t(copy.title)} placeholder={t(copy.title)} value={title} onChange={(e) => setTitle(e.target.value)} />
      <input className="field" style={FIELD} aria-label={t(copy.why)} placeholder={t(copy.why)} value={why} onChange={(e) => setWhy(e.target.value)} />
      <div className="row" style={{ gap: 8 }}>
        <label className="faint" style={{ fontSize: 12.5, flex: 1 }}>{t(copy.target)}
          <input className="field" style={FIELD} type="date" value={target} onChange={(e) => setTarget(e.target.value)} />
        </label>
        <label className="faint" style={{ fontSize: 12.5, flex: 1 }}>{t(copy.pace)}
          <input className="field" style={FIELD} type="number" min={0} max={60} value={pace} onChange={(e) => setPace(Number(e.target.value))} />
        </label>
      </div>
      <div className="row" style={{ gap: 8 }}>
        <span className="spacer" />
        <button type="button" className="btn ghost sm" onClick={onClose}>{t(copy.cancel)}</button>
        <button type="submit" className="btn primary sm" disabled={busy || !title.trim()}>{t(copy.submit)}</button>
      </div>
    </form>
  );
}
