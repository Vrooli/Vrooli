import { strings } from "../consts/strings";
import { useEffect, useState } from "react";
import { Link, useLocation } from "react-router-dom";
import { getPlan, type PrepDay, type SavedMealEligibility } from "../api/planning";
import { ensureWorkspace } from "../api/workspace";
import { useTranslation } from "../i18n";
import { formatDate } from "../i18n/format";
import { localDateString } from "../lib/dates";
import { prepRecipePath } from "../lib/prepLinks";
import "./PrepWindow.css";

function prepOptions(days: PrepDay[], review?: SavedMealEligibility) {
  return days.flatMap(({ date, meals, tasks }) => meals.flatMap(meal => {
    if (meal.leftoverFrom || meal.unknown || !meal.recipeId || !meal.revision) return [];
    if (review?.findings.some(f => f.date === date && f.slotName === meal.slotName &&
      (f.status === "ineligible" || f.status === "needs_information"))) return [];
    const steps = tasks?.filter(step => step.slotName === meal.slotName);
    if (!steps?.length) return [];
    const start = Math.min(...steps.map(step => step.startMinute));
    const elapsed = Math.max(...steps.map(step => step.startMinute + step.activeMinutes + step.passiveMinutes)) - start;
    const active = steps.reduce((sum, step) => sum + step.activeMinutes, 0);
    return elapsed > 0 ? [{ date, meal, elapsed, active, id: date + "|" + meal.slotName }] : [];
  })).sort((a, b) => a.date.localeCompare(b.date) || (b.meal.laterUses?.length ?? 0) - (a.meal.laterUses?.length ?? 0));
}

export function PrepWindow({ initialMinutes = 45 }: { initialMinutes?: number }) {
  const { t } = useTranslation();
  const location = useLocation();
  const [minutes, setMinutes] = useState(() => Math.max(15, Math.min(120, Math.round(initialMinutes / 5) * 5)));
  const [retry, setRetry] = useState(0);
  const [options, setOptions] = useState<ReturnType<typeof prepOptions> | null>();
  const [skip, setSkip] = useState<string[]>([]);
  useEffect(() => {
    let live = true;
    setOptions(undefined);
    const end = new Date();
    end.setDate(end.getDate() + 6);
    void ensureWorkspace().then(({ id }) => getPlan({
      workspaceId: id, fromDate: localDateString(), toDate: localDateString(end),
    }, { fresh: true })).then(({ draft, hasPlan, savedMealEligibility: review }) => {
      if (!live) return;
      if (review && (review.unavailable || review.planRevision !== draft.currentRevision)) {
        setOptions(null);
        return;
      }
      setOptions(hasPlan ? prepOptions(draft.prep?.days ?? [], review) : []);
    }).catch(() => { if (live) setOptions(null); });
    return () => { live = false; };
  }, [retry]);

  // Schedule whole recipes in sequence. Passive minutes still count against the clock.
  let used = 0;
  let handsOn = 0;
  const rows = options?.map(item => {
    const start = used;
    const included = !skip.includes(item.id) && used + item.elapsed <= minutes;
    if (included) {
      used += item.elapsed;
      handsOn += item.active;
    }
    return { ...item, start, included };
  });
  const duration = (value: number) => t(strings.layout.prep.duration, { value });
  const close = (event: React.MouseEvent<HTMLAnchorElement>) => {
    if (!event.ctrlKey && !event.metaKey && !event.shiftKey && !event.altKey) event.currentTarget.closest("dialog")?.close();
  };
  return <section className="prep-window">
    <small>{t(strings.layout.prep.title)}</small>
    <h2 id="prep-window-title">{t(strings.layout.prep.question)} <strong>{duration(minutes)}</strong></h2>
    <input type="range" aria-labelledby="prep-window-title" min={15} max={120} step={5} value={minutes}
      aria-valuetext={duration(minutes)} onChange={event => setMinutes(Number(event.target.value))} />
    <div className="prep-presets">{[20, 45, 75, 120].map(value =>
      <button type="button" key={value} aria-pressed={minutes === value} onClick={() => setMinutes(value)}>{duration(value)}</button>)}</div>
    {options === undefined ? <p role="status">{t(strings.layout.prep.loading)}</p>
      : options === null ? <p role="alert">{t(strings.layout.prep.error)} <button type="button" onClick={() => setRetry(retry + 1)}>{t(strings.layout.prep.retry)}</button></p>
      : !options.length ? <p>{t(strings.layout.prep.empty)}</p>
      : <>
        <p role="status">{used ? t(strings.layout.prep.summary, { total: used, active: handsOn })
          : t(strings.layout.prep.none)}</p>
        <div className="prep-track" aria-hidden="true">{rows?.map(row => row.included &&
          <span key={row.id} style={{ width: `${row.elapsed / minutes * 100}%` }} />)}</div>
        {rows?.map(({ id, date, meal, elapsed, included, start }) => <div className="prep-option" key={id}>
          <input type="checkbox" checked={included} aria-label={meal.recipeName}
            disabled={!included && elapsed > minutes - used}
            onChange={() => setSkip(included ? [...skip, id] : skip.filter(key => key !== id))} />
          <div><small>{formatDate(new Date(date + "T12:00:00"), { weekday: "short", day: "numeric", month: "short" })} · {meal.slotName}</small>
            <Link onClick={close} to={prepRecipePath(meal, { date, slotName: meal.slotName }, location.pathname + location.search + location.hash)}>{meal.recipeName}</Link>
          </div>
          <span>{included ? t(strings.layout.prep.span, { start, end: start + elapsed }) : duration(elapsed)}</span>
        </div>)}
      </>}
    <Link onClick={close} to="/week">{t(strings.layout.prep.week)}</Link>
  </section>;
}
