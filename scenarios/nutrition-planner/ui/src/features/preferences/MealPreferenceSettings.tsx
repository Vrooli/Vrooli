import { useEffect, useRef, useState } from "react";
import { getMealPreferences, newMealPreferenceEventKey, recordMealPreference, updateMealPreferences } from "../../api/preferences";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { mealSlotLabel } from "../meals/mealSlot";
import "./preferences.css";

type PreferenceCopy = typeof strings.mealPreferences;

type Preferences = Awaited<ReturnType<typeof getMealPreferences>>;
const reasonLabels: Partial<Record<string, PreferenceCopy[keyof PreferenceCopy]>> = {
  bored: strings.mealPreferences.activeBored,
  less_often: strings.mealPreferences.lessOften,
  keep_in_rotation: strings.mealPreferences.activeRotation,
};

function formattedDate(date: string, locale?: string) {
  return new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeZone: "UTC" }).format(new Date(`${date}T00:00:00Z`));
}

export function MealPreferenceSettings({ workspaceId }: { workspaceId: string }) {
  const { t, i18n } = useTranslation();
  const [preferences, setPreferences] = useState<Preferences>();
  const [days, setDays] = useState("");
  const [busy, setBusy] = useState(false);
  const [confirmReset, setConfirmReset] = useState(false);
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");
  const allowKeys = useRef(new Map<string, string>());

  useEffect(() => {
    let mounted = true;
    if (window.location.hash === "#meal-preferences") {
      document.getElementById("meal-preferences-heading")?.focus();
    }
    void getMealPreferences(workspaceId).then((latest) => {
      if (mounted) {
        setPreferences(latest);
        setDays(String(latest.cooldownDays));
      }
    }).catch((failure: unknown) => {
      if (mounted) setError(failure instanceof Error ? failure.message : t(strings.mealPreferences.loadError));
    });
    return () => { mounted = false; };
  }, [workspaceId, t]);

  async function change(action: { days: number } | { reset: true } | { allow: string } | { slotPair: { suggestedSlot: string; targetSlot: string; frequency: number } }) {
    setBusy(true);
    setError("");
    setNotice("");
    try {
      let latest: Preferences;
      if ("allow" in action) {
        const eventKey = allowKeys.current.get(action.allow) ?? newMealPreferenceEventKey();
        allowKeys.current.set(action.allow, eventKey);
        await recordMealPreference({ workspaceId, recipeId: action.allow, eventKey, source: "meal_choice", signal: "allow" });
        latest = await getMealPreferences(workspaceId);
        allowKeys.current.delete(action.allow);
        setNotice(t(strings.mealPreferences.allowSaved));
      } else if ("reset" in action) {
        latest = await updateMealPreferences(workspaceId, { resetLearned: true });
        setConfirmReset(false);
        setNotice(t(strings.mealPreferences.resetSaved));
      } else if ("slotPair" in action) {
        latest = await updateMealPreferences(workspaceId, { slotPairs: [action.slotPair] });
        setNotice(t(strings.mealPreferences.slotFrequencySaved));
      } else {
        latest = await updateMealPreferences(workspaceId, { cooldownDays: action.days });
        setNotice(t(strings.mealPreferences.daysSaved));
      }
      setPreferences(latest);
      setDays(String(latest.cooldownDays));
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : t(strings.mealPreferences.updateError));
    } finally {
      setBusy(false);
    }
  }

  const slotPairs = preferences?.slotPairs ?? [];
  return (
    <section id="meal-preferences" className="meal-feedback-card" aria-labelledby="meal-preferences-heading">
      <header>
        <h2 id="meal-preferences-heading" tabIndex={-1}>{t(strings.mealPreferences.settingsTitle)}</h2>
        <p>{t(strings.mealPreferences.settingsDescription)}</p>
      </header>
      {!preferences && !error && <p role="status">{t(strings.mealPreferences.loading)}</p>}
      {preferences && <>
        <form className="meal-preference-duration" onSubmit={(event) => { event.preventDefault(); void change({ days: Number(days) }); }}>
          <label htmlFor="meal-cooldown-days">{t(strings.mealPreferences.breakDays)}</label>
          <div className="meal-feedback-actions">
            <input id="meal-cooldown-days" type="number" min="1" max="60" value={days} onChange={(event) => setDays(event.target.value)} required />
            <button type="submit" disabled={busy || Number(days) === preferences.cooldownDays}>{t(strings.mealPreferences.saveDays)}</button>
          </div>
          <p>{t(strings.mealPreferences.breakExplanation)}</p>
        </form>
        <div className="meal-preference-duration">
          <h3>{t(strings.mealPreferences.slotFrequency)}</h3>
          <p>{t(strings.mealPreferences.slotFrequencyDescription)}</p>
          <div className="meal-slot-pairs">
            {["breakfast", "lunch", "dinner", "snack"].flatMap((suggestedSlot) => ["breakfast", "lunch", "dinner", "snack"]
              .filter((targetSlot) => targetSlot !== suggestedSlot).map((targetSlot) => {
                const pair = slotPairs.find((entry) => entry.suggestedSlot === suggestedSlot && entry.targetSlot === targetSlot);
                const id = `slot-pair-${suggestedSlot}-${targetSlot}`;
                return <div className="meal-slot-pair" key={`${suggestedSlot}-${targetSlot}`}>
                  <label htmlFor={id}>{t(strings.mealPreferences.slotPair, { suggested: mealSlotLabel(t, suggestedSlot), target: mealSlotLabel(t, targetSlot) })}</label>
                  <select id={id} value={pair?.frequency ?? 2} disabled={busy}
                    onChange={(event) => void change({ slotPair: { suggestedSlot, targetSlot, frequency: Number(event.target.value) } })}>
                    <option value={1}>{t(strings.mealPreferences.slotRarely)}</option>
                    <option value={2}>{t(strings.mealPreferences.slotSometimes)}</option>
                    <option value={3}>{t(strings.mealPreferences.slotOften)}</option>
                  </select>
                </div>;
              }))}
          </div>
        </div>
        <p>{t(strings.mealPreferences.effortHelp)}</p>
        {preferences.meals.length === 0 ? <p>{t(strings.mealPreferences.empty)}</p> :
          <ul className="meal-preference-list">
            {preferences.meals.map((meal) => {
              const reasonLabel = reasonLabels[meal.learnedSignal];
              return (
                <li key={meal.recipeId}>
                  <div>
                    <strong>{meal.recipeName}</strong>
                    {meal.excluded ? <p>{t(strings.mealPreferences.activeExcluded)}</p> : reasonLabel && <p>{t(reasonLabel)}</p>}
                    {!meal.excluded && meal.cooldownUntil && <p>{t(strings.mealPreferences.backOn, { date: formattedDate(meal.cooldownUntil, i18n.resolvedLanguage) })}</p>}
                    {meal.recentEffortFeedback && <p>{t(strings.mealPreferences.effortReports, { count: meal.recentEffortFeedback.mealDays })}</p>}
                    {!meal.excluded && meal.learnedSignal !== "keep_in_rotation" && meal.recentEffortFeedback?.expiresOn && <p>
                      {t(strings.mealPreferences.effortEffect, { date: formattedDate(meal.recentEffortFeedback.expiresOn, i18n.resolvedLanguage) })}
                    </p>}
                  </div>
                  {meal.excluded && <button type="button" disabled={busy} onClick={() => void change({ allow: meal.recipeId })}>{t(strings.mealPreferences.allow, { meal: meal.recipeName })}</button>}
                </li>
              );
            })}
          </ul>}
        {confirmReset ? <div className="meal-preference-reset">
          <p>{t(strings.mealPreferences.resetExplanation)}</p>
          <div className="meal-feedback-actions">
            <button type="button" disabled={busy} onClick={() => void change({ reset: true })}>{t(strings.mealPreferences.confirmReset)}</button>
            <button type="button" disabled={busy} onClick={() => setConfirmReset(false)}>{t(strings.actions.cancel)}</button>
          </div>
        </div> : <button className="meal-preference-reset-button" type="button" disabled={busy || !preferences.meals.some((meal) => meal.learnedSignal || meal.recentEffortFeedback)} onClick={() => setConfirmReset(true)}>{t(strings.mealPreferences.reset)}</button>}
      </>}
      {notice && <p role="status" className="meal-feedback-notice">{notice}</p>}
      {error && <p role="alert" className="text-app-danger">{error}</p>}
    </section>
  );
}
