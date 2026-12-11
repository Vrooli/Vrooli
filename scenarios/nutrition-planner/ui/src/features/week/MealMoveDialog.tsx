import { Code, ConnectError } from "@connectrpc/connect";
import { OverlayActionBar } from "@vrooli/react-component-library/OverlayActionBar/1";
import { ArrowDown, ArrowLeftRight, CalendarDays } from "lucide-react";
import { useCallback, useEffect, useId, useRef, useState } from "react";
import { applyPlan, previewMealMove, type MealMoveChoice, type MealMoveReview, type PlanDraft, type PlanOccurrence, type PrepSlot } from "../../api/planning";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { useDialogFocusTrap } from "../../lib/useDialogFocusTrap";
import { SwapNutrition } from "../nutrition/CoverageTable";
import { PrepImpact } from "./WeekPrep";
import { sameMealSlot } from "./weekAllocations";
import { formatLongDate, mealSlotLabel, operationError, shoppingFacts } from "./weekCopy";
import "./mealMove.css";

const copy = strings.mealMove;
const week = strings.week;

function mealAt(draft: PlanDraft, slot: PrepSlot) {
  return draft.occurrences.find((meal) => sameMealSlot(meal, slot));
}

function slotTitle(slot: PrepSlot) {
  return `${formatLongDate(slot.date)} · ${mealSlotLabel(slot.slotName)}`;
}

export function MealMoveDialog({ workspaceId, saved, source, initialDestination, dates, slotNames, onClose, onApplied, onRefresh }: {
  workspaceId: string;
  saved: PlanDraft;
  source: PrepSlot;
  initialDestination?: PrepSlot;
  dates: string[];
  slotNames: string[];
  onClose: () => void;
  onApplied: (draft: PlanDraft, destination: PrepSlot, undoId?: string) => void;
  onRefresh: () => void;
}) {
  const { t } = useTranslation();
  const dialogId = useId();
  const heading = useRef<HTMLHeadingElement>(null);
  const inFlight = useRef<AbortController>();
  const applying = useRef(false);
  const [destination, setDestination] = useState<PrepSlot>(initialDestination ?? { date: "", slotName: source.slotName });
  const [choice, setChoice] = useState<MealMoveChoice>();
  const [review, setReview] = useState<MealMoveReview>();
  const [busy, setBusy] = useState<"preview" | "apply">();
  const [error, setError] = useState("");
  const [stale, setStale] = useState(false);
  const close = useCallback(() => {
    if (!applying.current) onClose();
  }, [onClose]);
  useDialogFocusTrap(true, close, ".meal-move-dialog");
  useEffect(() => () => inFlight.current?.abort(), []);
  useEffect(() => {
    if (review) heading.current?.focus();
  }, [review]);

  const sourceMeal = mealAt(saved, source);
  const target = mealAt(saved, destination);
  const sameSlot = sameMealSlot(source, destination);
  const occupied = Boolean(target?.recipeId && !sameSlot);
  const action = occupied ? choice : "move";
  const canReview = Boolean(destination.date && destination.slotName && !sameSlot && !target?.locked && action && !stale);
  const editDestination = (next: PrepSlot) => {
    setDestination(next);
    setChoice(undefined);
    setError("");
  };

  async function preview() {
    if (!action || !canReview || inFlight.current) return;
    const request = new AbortController();
    inFlight.current = request;
    setBusy("preview");
    setError("");
    try {
      setReview(await previewMealMove({
        workspaceId, expectedRevision: saved.currentRevision, source, destination, action,
      }, request.signal));
    } catch (err) {
      if (!request.signal.aborted) {
        setError(operationError(err, copy.previewFailed));
        setStale(err instanceof ConnectError && err.code === Code.Aborted);
      }
    } finally {
      if (!request.signal.aborted) setBusy(undefined);
      inFlight.current = undefined;
    }
  }

  async function apply() {
    if (!review || applying.current || stale) return;
    applying.current = true;
    setBusy("apply");
    setError("");
    try {
      const applied = await applyPlan({ workspaceId, expectedRevision: review.revision, draft: review.draft });
      onApplied({
        ...review.draft,
        inputReferences: applied.inputReferences ?? review.draft.inputReferences,
        currentRevision: applied.revision,
      }, destination, applied.undoId);
    } catch (err) {
      setError(operationError(err, copy.applyFailed));
      setStale(err instanceof ConnectError && err.code === Code.Aborted);
    } finally {
      applying.current = false;
      setBusy(undefined);
    }
  }

  const primary = review ? {
    id: "apply-meal-move", label: t(busy === "apply" ? week.saving : copy.apply),
    onSelect: () => void apply(), disabled: Boolean(busy || stale), primary: true,
  } : {
    id: "review-meal-move", label: t(copy.review), onSelect: () => void preview(),
    disabled: !canReview || Boolean(busy), primary: true,
  };

  return <>
    <div className="today-swap-backdrop" aria-hidden="true" />
    <div role="dialog" aria-modal="true" aria-labelledby={dialogId} className="today-swap-sheet week-swap-dialog meal-move-dialog">
      <div className="week-swap-dialog-content">
        <h2 id={dialogId} tabIndex={-1} ref={heading}>{t(review ? copy.review : copy.title)}</h2>
        <div className="meal-move-origin">
          <CalendarDays aria-hidden="true" />
          <div><strong>{sourceMeal?.recipeName}</strong><span>{slotTitle(source)}</span></div>
        </div>
        {!review && <>
          <div className="meal-move-fields">
            <label>{t(copy.date)}<select data-dialog-initial-focus value={destination.date} disabled={Boolean(busy)} onChange={(event) => editDestination({ ...destination, date: event.target.value })}>
              <option value="">{t(copy.pickDate)}</option>
              {dates.map((date) => <option key={date} value={date}>{formatLongDate(date)}</option>)}
            </select></label>
            <label>{t(copy.slot)}<select value={destination.slotName} disabled={Boolean(busy)} onChange={(event) => editDestination({ ...destination, slotName: event.target.value })}>
              {slotNames.map((slotName) => <option key={slotName} value={slotName}>{mealSlotLabel(slotName)}</option>)}
            </select></label>
          </div>
          {sameSlot && <p className="meal-move-message">{t(copy.sameSlot)}</p>}
          {target?.locked && <p className="meal-move-message">{t(copy.locked, { recipe: target.recipeName })}</p>}
          {occupied && !target?.locked && <fieldset className="meal-move-choices" disabled={Boolean(busy)}>
            <legend>{t(copy.occupied, { recipe: target?.recipeName })}</legend>
            <label><input type="radio" name={dialogId} checked={choice === "swap"} onChange={() => { setChoice("swap"); setError(""); }} />
              <ArrowLeftRight aria-hidden="true" />
              <span><strong>{t(copy.swap)}</strong><small>{t(copy.swapHelp)}</small></span>
            </label>
            <label><input type="radio" name={dialogId} checked={choice === "replace"} onChange={() => { setChoice("replace"); setError(""); }} />
              <ArrowDown aria-hidden="true" />
              <span><strong>{t(copy.replace)}</strong><small>{t(copy.replaceHelp, { recipe: target?.recipeName })}</small></span>
            </label>
          </fieldset>}
        </>}
        {review && <MoveReview review={review} source={source} destination={destination} target={target} choice={action} />}
        {error && <p role="alert" className="meal-move-message text-app-danger">{error}</p>}
        {busy === "preview" && <p role="status" className="meal-move-message">{t(copy.reviewing)}</p>}
        {stale && <button type="button" className="week-quiet-button" onClick={onRefresh}>{t(copy.reload)}</button>}
        {review && !stale && <button type="button" className="week-quiet-button" disabled={Boolean(busy)}
          onClick={() => { setReview(undefined); setError(""); requestAnimationFrame(() => heading.current?.focus()); }}>{t(copy.edit)}</button>}
      </div>
      <OverlayActionBar className="week-swap-action-bar" label={t(copy.title)} actions={[
        primary,
        { id: "cancel-meal-move", label: t(strings.actions.cancel), onSelect: close, disabled: busy === "apply" },
      ]} />
    </div>
  </>;
}

function MoveReview({ review, source, destination, target, choice }: {
  review: MealMoveReview;
  source: PrepSlot;
  destination: PrepSlot;
  target?: PlanOccurrence;
  choice?: MealMoveChoice;
}) {
  const { t } = useTranslation();
  const leftovers = review.changed.filter((slot) => !sameMealSlot(slot, source) && !sameMealSlot(slot, destination));
  return <>
    {choice === "replace" && <p className="meal-move-message">{t(copy.removed, { recipe: target?.recipeName })}</p>}
    <ul className="meal-move-result">
      {[destination, source].map((slot) => {
        const meal = mealAt(review.draft, slot);
        const portions = meal?.recipeId ? meal.householdQuantity || meal.quantity : undefined;
        return <li key={slot.date + slot.slotName}>
          <span>{slotTitle(slot)}</span><strong>{meal?.recipeName || t(week.openSlotHeading)}</strong>
          {portions && <small>{t(portions === "1" ? week.portionOne : week.portionOther, { amount: portions })}</small>}
        </li>;
      })}
    </ul>
    {leftovers.length > 0 && <section className="meal-move-leftovers">
      <h3>{t(week.leftoverChanges)}</h3>
      <ul>{leftovers.map((slot) => {
        const meal = mealAt(review.draft, slot);
        return <li key={slot.date + slot.slotName}><strong>{meal?.recipeName} · {slotTitle(slot)}</strong>
          {meal?.leftoverSourceDate && meal.leftoverSourceSlot && <span>{t(copy.leftoverFrom, {
            slot: slotTitle({ date: meal.leftoverSourceDate, slotName: meal.leftoverSourceSlot }),
          })}</span>}
        </li>;
      })}</ul>
    </section>}
    {Boolean(review.shoppingChanges.length || review.prepChanges?.length || review.nutritionChanges?.length) && <details className="week-swap-detail">
      <summary>{t(week.moreSwapImpact)}</summary>
      {review.shoppingChanges.length > 0 && <ul className="week-swap-facts">{review.shoppingChanges.map(({ key, before, after }) => {
        const line = after ?? before;
        return line && <li key={key}>
          <strong>{t(before && after ? week.shoppingChanged : after ? week.shoppingAdded : week.shoppingRemoved)} {line.label}</strong>
          <p>{t(week.shoppingLine, shoppingFacts(line))}</p>
        </li>;
      })}</ul>}
      <PrepImpact changes={review.prepChanges} />
      <SwapNutrition changes={review.nutritionChanges} />
    </details>}
  </>;
}
