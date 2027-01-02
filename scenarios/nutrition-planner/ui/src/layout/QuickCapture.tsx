import { recordActivity } from "../api/activity";
import { MovementHistory } from "../features/movement/MovementHistory";
import { NoochIcon } from "../nooch/icons";
import { strings } from "../consts/strings";
import { useEffect, useRef, useState } from "react";
import { listInventoryEvents, recordInventoryEvent } from "../api/inventory";
import { getCoverage, recordIntake, setMealIntake } from "../api/nutrition";
import { getPlan, type PlanOccurrence } from "../api/planning";
import { ensureWorkspace } from "../api/workspace";
import { itemStockEventIds, latestStockLots } from "../features/offline/revalidateActualDrafts";
import { useTranslation } from "../i18n";
import { localDateString } from "../lib/dates";
import { Plate } from "../nooch/Plate";
import "./quick-capture.css";

import { parseCapture, parseMovement, publishCapture } from "./capture";

type Meal = PlanOccurrence & { revision: bigint };

async function plannedMeals(workspaceId: string, date: string) {
  const range = { workspaceId, fromDate: date, toDate: date };
  const [{ draft }, days] = await Promise.all([getPlan(range), getCoverage({ ...range, localDate: date })]);
  const recorded = days.find(day => day.date === date)?.mealIntakes;
  return draft.occurrences.filter(item => item.date === date && item.recipeRevision && !item.leftoverSourceDate &&
    !recorded?.some(entry => entry.slotName === (item.slotName ?? "meal")))
    .map(item => ({ ...item, revision: draft.currentRevision }));
}

const movementCopy = strings.layout.movement;
const presets = [movementCopy.run, movementCopy.cycle, movementCopy.strength, movementCopy.yoga, movementCopy.walk, movementCopy.swim];

export function QuickCapture({ onClose, movement = false }: { onClose: () => void; movement?: boolean }) {
  const { t } = useTranslation();
  const [text, setText] = useState("");
  const [meals, setMeals] = useState<Meal[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [date] = useState(() => localDateString());
  const request = useRef<{ text: string; id: string }>();
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => {
    input.current?.focus();
    if (movement) return;
    let active = true;
    void ensureWorkspace().then(({ id }) => plannedMeals(id, date)).then(items => {
      if (active) setMeals(items);
    }).catch(() => { /* Manual entries remain available without a plan. */ });
    return () => { active = false; };
  }, [date, movement]);
  const parsed = movement ? parseMovement(text) : parseCapture(text);
  const matches = meals.filter(meal => meal.recipeName.toLowerCase().includes(text.trim().toLowerCase()));
  function edit(value: string) {
    setText(value);
    setError("");
    input.current?.focus();
  }

  async function save(meal?: Meal) {
    if (busy || (!meal && parsed.kind === "search") || (parsed.kind === "activity" && !parsed.valid)) return;
    setBusy(true);
    setError("");
    try {
      const { id: workspaceId } = await ensureWorkspace();
      if (request.current?.text !== text) request.current = { text, id: crypto.randomUUID() };
      const id = request.current.id;
      if (meal?.recipeRevision) {
        await setMealIntake({ workspaceId, date, slotName: meal.slotName ?? "meal", recipeId: meal.recipeId,
          recipeRevision: BigInt(meal.recipeRevision), expectedPlanRevision: meal.revision, expectedIntake: {},
          quantity: meal.quantity ?? "1", remainingQuantity: "0" });
      } else if (parsed.kind === "activity") {
        await recordActivity({ workspaceId, date, id, description: parsed.description && parsed.description !== parsed.energyKcal ?
          parsed.description : t(movementCopy.title), energyKcal: parsed.energyKcal });
      } else if (parsed.kind === "intake") {
        await recordIntake({ workspaceId, date, id, nutrientId: "energy_kcal", amount: parsed.amount, unit: "kcal",
          reason: parsed.label || "user-recorded intake" });
      } else if (parsed.kind === "stock") {
        const lots = latestStockLots(await listInventoryEvents(workspaceId, { fresh: true }));
        const matching = [...lots.values()].filter(entry => entry.itemId.toLowerCase() === parsed.item.toLowerCase() &&
          entry.kind !== "purchase_reversal" && entry.amountMode !== "out");
        if (parsed.out && matching.length > 1) {
          setError(t(strings.layout.capture.multiple));
          return;
        }
        const lot = parsed.out ? matching[0] : undefined;
        await recordInventoryEvent({ workspaceId, id, itemId: lot?.itemId ?? parsed.item, kind: "assertion",
          lotId: lot?.lotId || lot?.id || `lot-${id}`, storage: lot?.storage || "pantry", amount: "unknown",
          amountMode: parsed.out ? "out" : "unknown", unit: "",
          stockDraftBase: { latestEventId: lot?.id ?? "", matchingEventIds: lot ? [] : itemStockEventIds(lots, parsed.item) } });
      } else return;
      publishCapture(parsed.kind === "search" ? "intake" : parsed.kind);
      if (movement) {
        request.current = undefined;
        setText("");
        return;
      }
      onClose();
    } catch {
      setError(t(strings.layout.capture.failed));
    } finally {
      setBusy(false);
    }
  }

  const hint = t(movement ? movementCopy.hint : strings.layout.capture.hint);
  return <form className="quick-capture" onSubmit={event => { event.preventDefault(); void save(); }}>
    {movement && <h2>{t(movementCopy.question)}</h2>}
    <div className={movement ? "movement-input" : undefined}>
      {movement && <NoochIcon name="bolt" />}
      <input ref={input} type="text" autoComplete="off" placeholder={hint} aria-label={hint} value={text} disabled={busy} onChange={event => edit(event.target.value)} />
    </div>
    {movement && <div className="capture-chips">{presets.map(key =>
      <button key={key} type="button" disabled={busy} className="chip" onClick={() => edit(t(key))}>{t(key)}</button>)}</div>}
    {!movement && !text.trim() && <>
      <h3>{t(strings.layout.capture.fast)}</h3>
      <div className="capture-chips">{[100,250,350,500,750].map(amount =>
        <button type="button" className="chip" key={amount} onClick={() => edit(`${amount} cal`)}>{t(strings.layout.capture.kcal, { amount })}</button>)}</div>
    </>}
    {parsed.kind === "search" && matches.length > 0 && <>
      <h3>{t(strings.layout.capture.planned)}</h3>
      {matches.slice(0,3).map(meal => <button className="capture-meal" type="button" key={meal.slotName} disabled={busy} onClick={() => void save(meal)}>
        <Plate seed={meal.recipeId} name={meal.recipeName} />
        <span>{t(strings.layout.capture.ate, { name: meal.recipeName })}<small>{meal.slotName}</small></span>
      </button>)}
    </>}
    {!movement && !text.trim() && <>
      <h3>{t(strings.layout.capture.examples)}</h3>
      <div className="capture-chips">{["banana, 100 cal","ran 7 miles","out of tofu","have rice"].map(example =>
        <button className="chip" type="button" key={example} onClick={() => edit(example)}>“{example}”</button>)}</div>
    </>}
    {parsed.kind === "activity" && <>
      {text.trim() && parsed.valid && <div className="capture-result movement-result">
        <strong><NoochIcon name="bolt" />{parsed.description !== parsed.energyKcal && parsed.description}
          {parsed.energyKcal && <span>{t(strings.layout.capture.kcal, { amount: parsed.energyKcal })}</span>}
        </strong>
        <button className="btn pri lg" type="submit" disabled={busy}>{t(movementCopy.log)}</button>
      </div>}
      <p className="sm mut" role="status">{t(text.trim() && !parsed.valid ? movementCopy.invalid : movementCopy.help)}</p>
    </>}
    {movement && <MovementHistory date={date} />}
    {text.trim() && parsed.kind === "search" && !matches.length && <p role="status">{t(strings.layout.capture.help)}</p>}
    {(parsed.kind === "intake" || parsed.kind === "stock") && <div className="capture-result">
      <strong>{parsed.kind === "intake" ? [parsed.label, `${parsed.amount} kcal`].filter(Boolean).join(" · ") :
        parsed.out ? t(strings.layout.capture.out, { item: parsed.item }) :
        t(strings.layout.capture.add, { item: parsed.item })}</strong>
      <button type="submit" className="btn pri" disabled={busy}>{parsed.kind === "intake" ?
        t(strings.layout.capture.log) : t(strings.layout.capture.update)}</button>
    </div>}
    {error && <p role="alert">{error}</p>}
  </form>;
}
