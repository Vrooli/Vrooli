import { useRef, useState } from "react";
import { Link } from "react-router-dom";
import { newMealPreferenceEventKey, recordMealPreference, type FeedbackReason, type MealChoice, type PreferenceMeal } from "../../api/preferences";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import "./preferences.css";

type PreferenceCopy = typeof strings.mealPreferences;

const reasons: readonly { signal: FeedbackReason; label: PreferenceCopy[keyof PreferenceCopy] }[] = [
  { signal: "bored", label: strings.mealPreferences.bored },
  { signal: "too_much_work", label: strings.mealPreferences.tooMuchWork },
  { signal: "missing_ingredients", label: strings.mealPreferences.missingIngredients },
  { signal: "different_craving", label: strings.mealPreferences.differentCraving },
  { signal: "social_meal", label: strings.mealPreferences.socialMeal },
  { signal: "still_hungry", label: strings.mealPreferences.stillHungry },
  { signal: "other", label: strings.mealPreferences.other },
];

const choices: readonly { signal: MealChoice; label: PreferenceCopy[keyof PreferenceCopy] }[] = [
  { signal: "keep_in_rotation", label: strings.mealPreferences.keepInRotation },
  { signal: "less_often", label: strings.mealPreferences.lessOften },
  { signal: "exclude", label: strings.mealPreferences.exclude },
];

export function MealFeedback({ workspaceId, meal, source, onDismiss }: {
  workspaceId: string;
  meal: PreferenceMeal;
  source: "swap" | "deviation";
  onDismiss?: () => void;
}) {
  const { t } = useTranslation();
  const eventKeys = useRef(new Map<string, string>());
  const [saving, setSaving] = useState(false);
  const [reason, setReason] = useState<FeedbackReason>();
  const [choice, setChoice] = useState<MealChoice>();
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  async function save(selection: { reason: FeedbackReason } | { choice: MealChoice }) {
    setSaving(true);
    setError("");
    const signal = "reason" in selection ? selection.reason : selection.choice;
    try {
      const eventKey = eventKeys.current.get(signal) ?? newMealPreferenceEventKey();
      eventKeys.current.set(signal, eventKey);
      const context = { workspaceId, eventKey, recipeId: meal.recipeId, mealDate: meal.date, slotName: meal.slotName ?? "meal" };
      if ("reason" in selection) {
        await recordMealPreference({ ...context, source, signal: selection.reason });
        setReason(selection.reason);
        setNotice(selection.reason === "bored" ? t(strings.mealPreferences.boredSaved) : t(strings.mealPreferences.reasonSaved));
      } else {
        await recordMealPreference({ ...context, source: "meal_choice", signal: selection.choice });
        eventKeys.current.delete(signal);
        setChoice(selection.choice);
        setNotice(selection.choice === "exclude" ? t(strings.mealPreferences.excludedSaved) : selection.choice === "less_often" ? t(strings.mealPreferences.lessOftenSaved) : t(strings.mealPreferences.rotationSaved));
      }
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : t(strings.mealPreferences.saveError));
    } finally {
      setSaving(false);
    }
  }

  return (
    <div className="meal-feedback-content">
      {reason ? <p className="meal-feedback-choice">{t(reasons.find((item) => item.signal === reason)?.label ?? strings.mealPreferences.other)}</p> :
        <fieldset disabled={saving}>
          <legend>{source === "swap" ? t(strings.mealPreferences.whySwap) : t(strings.mealPreferences.whatChanged)} <span>{t(strings.mealPreferences.optional)}</span></legend>
          <div className="meal-feedback-actions">
            {reasons.map((item) => <button type="button" key={item.signal} onClick={() => void save({ reason: item.signal })}>{t(item.label)}</button>)}
          </div>
        </fieldset>}
      <fieldset disabled={saving}>
        <legend>{t(strings.mealPreferences.mealSuggestions, { meal: meal.recipeName })}</legend>
        <div className="meal-feedback-actions">
          {choices.map((item) => <button type="button" key={item.signal} aria-pressed={item.signal === choice} disabled={item.signal === choice || (choice === "exclude" && item.signal !== choice)} onClick={() => void save({ choice: item.signal })}>{t(item.label)}</button>)}
        </div>
      </fieldset>
      {error && <p role="alert" className="text-app-danger">{error}</p>}
      {notice && <p role="status" className="meal-feedback-notice">{notice}</p>}
      <div className="meal-feedback-footer">
        <Link to="/settings#meal-preferences">{t(strings.mealPreferences.manage)}</Link>
        {onDismiss && <button type="button" onClick={onDismiss} disabled={saving}>{reason || choice ? t(strings.mealPreferences.done) : t(strings.mealPreferences.dismiss)}</button>}
      </div>
    </div>
  );
}

export function SwapFeedback({ workspaceId, meal, onDismiss }: { workspaceId: string; meal: PreferenceMeal; onDismiss: () => void }) {
  const { t } = useTranslation();
  return (
    <section className="meal-feedback-card" aria-label={t(strings.mealPreferences.swapRegion)}>
      <h2>{t(strings.mealPreferences.swapSaved)}</h2>
      <MealFeedback workspaceId={workspaceId} meal={meal} source="swap" onDismiss={onDismiss} />
    </section>
  );
}

export function MealDeviationFeedback({ workspaceId, meal }: { workspaceId: string; meal: PreferenceMeal }) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  return (
    <details className="meal-feedback-card meal-deviation-feedback" onToggle={(event) => setOpen(event.currentTarget.open)}>
      <summary>{t(strings.mealPreferences.mealFeedback)}</summary>
      <div hidden={!open}>
        <MealFeedback workspaceId={workspaceId} meal={meal} source="deviation" />
      </div>
    </details>
  );
}
