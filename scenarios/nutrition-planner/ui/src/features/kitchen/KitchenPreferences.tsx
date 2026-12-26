import { useEffect, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { ShieldAlert } from "lucide-react";
import { Code, ConnectError } from "@connectrpc/connect";
import { Button } from "@vrooli/react-component-library/Button/2";
import type { Profile } from "@vrooli/proto-types/nutrition-planner/v1/profile/profile_pb";
import type { Recipe } from "@vrooli/proto-types/nutrition-planner/v1/recipe/recipe_pb";
import { Link } from "react-router-dom";

import { evaluateFoodRules, type FoodRules } from "../../api/eligibility";
import { getPlan } from "../../api/planning";
import { applyProfile, getProfile, setTemporaryPriorities, type TemporaryPriorityInput } from "../../api/profile";
import { getRecipeRevision } from "../../api/recipes";
import { strings } from "../../consts/strings";
import { getCurrentLocale, useTranslation } from "../../i18n";
import { localDateString } from "../../lib/dates";
import { isFlexibleMeal, planningDateInZone, type PriorityMeal } from "../../lib/priorityScope";
import { mealSlotLabel } from "../meals/mealSlot";
import { weekMealId } from "../week/weekAllocations";
import { PlanningPriorities, type PriorityWeights } from "./PlanningPriorities";
import "./kitchen-preferences.css";

const copy = strings.kitchenPreferences;
const knownAllergens = ["eggs", "fish", "milk", "peanut", "sesame", "shellfish", "soy", "tree_nuts", "wheat"];
const foodLabels = strings.kitchenFood;
function hasFoodLabel(id: string): id is keyof typeof foodLabels {
  return Object.prototype.hasOwnProperty.call(foodLabels, id);
}
const getWeights = ({ costWeight, effortWeight, varietyWeight }: PriorityWeights): PriorityWeights => ({ costWeight, effortWeight, varietyWeight });

type Rule = { id: string; kind: "allergy" | "group" };
type RuleResult = Awaited<ReturnType<typeof evaluateFoodRules>>[number];
type MealReview = { date: string; slot: string; name: string; reasons: RuleResult[]; evidenceUnavailable: boolean };
type Review = { checkedMeals: number; findings: MealReview[] };

function proposedRules(profile: Profile, rule?: Rule): FoodRules {
  return {
    activeRules: profile.activeRules,
    allergies: rule?.kind === "allergy" ? [...profile.allergies, rule.id] : profile.allergies,
    excludedGroups: rule?.kind === "group" ? [...profile.excludedGroups, rule.id] : profile.excludedGroups,
  };
}

function planLink(date: string, slotName?: string) {
  const monday = new Date(`${date}T12:00:00`);
  monday.setDate(monday.getDate() - (monday.getDay() + 6) % 7);
  const fragment = slotName ? `#${weekMealId({ date, slotName })}` : "";
  return `/week?start=${localDateString(monday)}&date=${date}&range=day${fragment}`;
}

async function reviewPlannedMeals(profile: Profile, rules: FoodRules, recipes: Recipe[]): Promise<Review> {
  const today = new Date();
  const end = new Date(today);
  end.setDate(end.getDate() + 6);
  const saved = await getPlan({ workspaceId: profile.workspaceId, fromDate: localDateString(today), toDate: localDateString(end) }, { fresh: true });
  const occurrences = saved.draft.occurrences.filter((meal) => meal.recipeId);
  const assessments = new Map<string, Promise<RuleResult[]>>();
  const rows = await Promise.all(occurrences.map(async (meal): Promise<MealReview> => {
    const label = { date: meal.date, slot: meal.slotName ?? "meal", name: meal.recipeName };
    if (!meal.recipeRevision || !Number.isSafeInteger(meal.recipeRevision) || meal.recipeRevision < 1) {
      return { ...label, reasons: [], evidenceUnavailable: true };
    }
    const revision = BigInt(meal.recipeRevision);
    const key = JSON.stringify([meal.recipeId, meal.recipeRevision]);
    let assessment = assessments.get(key);
    if (!assessment) {
      const known = recipes.find((recipe) => recipe.id === meal.recipeId && recipe.revision === revision);
      assessment = (known ? Promise.resolve(known) : getRecipeRevision(profile.workspaceId, meal.recipeId, revision))
        .then((pinned) => evaluateFoodRules(profile.workspaceId, rules, pinned, profile.revision));
      assessments.set(key, assessment);
    }
    try {
      return { ...label, reasons: await assessment, evidenceUnavailable: false };
    } catch {
      return { ...label, reasons: [], evidenceUnavailable: true };
    }
  }));
  return { checkedMeals: rows.length, findings: rows.filter((meal) => meal.evidenceUnavailable || meal.reasons.length > 0) };
}

async function findAffectedReviewPath(workspaceId: string, scope?: TemporaryPriorityInput): Promise<string | undefined> {
  if (!scope) return;
  const today = planningDateInZone(scope.timeZone);
  const fromDate = scope.fromDate > today ? scope.fromDate : today;
  const toDate = scope.throughDate || scope.fromDate;
  if (toDate < fromDate) return;
  try {
    const { draft, hasPlan } = await getPlan({ workspaceId, fromDate, toDate }, { fresh: true });
    if (!hasPlan) return;
    const firstDate = draft.occurrences
      .filter((meal) => meal.date >= fromDate && meal.date <= toDate && isFlexibleMeal(meal)
        && (!scope.slotName || (meal.slotName ?? "meal") === scope.slotName))
      .map((meal) => meal.date).sort()[0];
    if (firstDate) return planLink(firstDate);
  } catch {
    // The saved priorities still apply if the current plan cannot be checked.
  }
}

export function KitchenPreferences({ profile, recipes, meal, onSaved }: { profile?: Profile; recipes: Recipe[]; meal?: PriorityMeal; onSaved: (profile: Profile) => void }) {
  const { t } = useTranslation();
  const locale = getCurrentLocale();
  const list = new Intl.ListFormat(locale, { type: "unit" });
  function foodName(id: string) {
    const code = id.replace(/-/g, "_");
    const key = hasFoodLabel(code) ? foodLabels[code] : undefined;
    return key ? t(key) : id.replace(/[_-]/g, " ");
  }
  const [selection, setSelection] = useState("");
  const [servingsInput, setServingsInput] = useState<string>();
  const [review, setReview] = useState<Review>();
  const [reviewFailed, setReviewFailed] = useState(false);
  const [ruleSaved, setRuleSaved] = useState(false);
  const [clearedScope, setClearedScope] = useState<TemporaryPriorityInput>();
  const [reloadCount, setReloadCount] = useState(0);
  const [activity, setActivity] = useState<"reviewing" | "saving" | "reloading">();
  const [message, setMessage] = useState("");
  const [error, setError] = useState("");
  const [stale, setStale] = useState(false);
  const reviewHeading = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    if (review) reviewHeading.current?.focus();
  }, [review]);
  const reviewScope = profile?.temporaryPriorities ?? clearedScope;
  const workspaceId = profile?.workspaceId ?? "";
  const { data: priorityReview } = useQuery({
    queryKey: ["affectedPriorityReview", workspaceId, profile?.revision.toString(), reviewScope],
    enabled: Boolean(workspaceId && reviewScope),
    queryFn: async () => (await findAffectedReviewPath(workspaceId, reviewScope)) ?? null,
    retry: false,
  });

  if (!profile) {
    return <article className="kitchen-card kitchen-preferences-empty">
      <h2>{t(copy.noProfile)}</h2>
      <Link to="/setup">{t(copy.startSetup)}</Link>
    </article>;
  }
  const saved = profile;
  const allergies = [...new Set([...knownAllergens, ...recipes.flatMap((recipe) => Object.keys(recipe.allergenEvidence))])].sort();
  const groups = [...new Set(recipes.flatMap((recipe) => recipe.groups))].sort();
  const options: Rule[] = [
    ...allergies.filter((id) => !saved.allergies.includes(id)).map((id): Rule => ({ kind: "allergy", id })),
    ...groups.filter((id) => !saved.excludedGroups.includes(id) && !saved.activeRules.includes(id)).map((id): Rule => ({ kind: "group", id })),
  ];
  const rule = options.find(({ kind, id }) => selection === `${kind}:${id}`);
  const hasRules = saved.allergies.length + saved.excludedGroups.length + saved.activeRules.length > 0;
  const working = activity !== undefined;
  const savedServings = saved.householdServings ?? 1;
  const requestedServings = servingsInput ?? String(savedServings);
  const householdServings = Number(requestedServings);
  const servingsValid = Number.isInteger(householdServings) && householdServings >= 1 && householdServings <= 2147483647;

  async function savePreferences(operation: () => Promise<void>) {
    if (working || stale) return false;
    setActivity("saving");
    setError("");
    setMessage("");
    try {
      await operation();
      return true;
    } catch (reason) {
      if (reason instanceof ConnectError && reason.code === Code.Aborted) {
        setStale(true);
        setError(t(copy.profileChanged));
      } else {
        setError(t(copy.saveError));
      }
      return false;
    } finally {
      setActivity(undefined);
    }
  }

  function update(next: { weights?: PriorityWeights; rule?: Rule; householdServings?: number }) {
    return savePreferences(async () => {
      const { allergies, excludedGroups } = proposedRules(saved, next.rule);
      const response = await applyProfile({
        workspaceId: saved.workspaceId, expectedRevision: saved.revision, preset: saved.preset, householdServings: next.householdServings,
        allergies, excludedGroups, appliances: saved.appliances, cookware: saved.cookware, tools: saved.tools,
        ...(next.weights ?? getWeights(saved)),
        ...(next.weights && Object.values(next.weights).every((weight) => weight === 0) ? { useNeutralRanking: true } : {}),
      });
      onSaved(response.profile);
      if (next.householdServings !== undefined) {
        setServingsInput(undefined);
        setMessage(t(copy.householdServingsSaved));
      } else if (next.weights) {
        setMessage(t(copy.prioritiesSaved));
      } else {
        setSelection("");
        setRuleSaved(true);
        reviewHeading.current?.focus();
      }
    });
  }

  function updateTemporary(temporaryPriorities?: TemporaryPriorityInput) {
    return savePreferences(async () => {
      const next = await setTemporaryPriorities({ workspaceId: saved.workspaceId, expectedRevision: saved.revision, temporaryPriorities });
      onSaved(next);
      setMessage(t(temporaryPriorities ? copy.temporaryApplied : copy.temporaryCleared));
      setClearedScope(temporaryPriorities ? undefined : saved.temporaryPriorities);
    });
  }

  async function reload() {
    setActivity("reloading");
    try {
      const latest = await getProfile(saved.workspaceId);
      if (!latest) throw new Error("Missing profile");
      setReloadCount((count) => count + 1);
      setReview(undefined);
      setReviewFailed(false);
      setRuleSaved(false);
      setClearedScope(undefined);
      setSelection("");
      setServingsInput(undefined);
      setStale(false);
      setError("");
      onSaved(latest);
    } catch {
      setError(t(copy.reloadError));
    } finally {
      setActivity(undefined);
    }
  }

  async function checkMeals() {
    setActivity("reviewing");
    setError("");
    setMessage("");
    setReviewFailed(false);
    setRuleSaved(false);
    try {
      setReview(await reviewPlannedMeals(saved, proposedRules(saved, rule), recipes));
    } catch {
      setReviewFailed(true);
    } finally {
      setActivity(undefined);
    }
  }

  return <div className="kitchen-preferences-layout">
    {(error || message) && <div className="kitchen-preferences-message">
      {error && <p role="alert">{error}</p>}
      {message && <p role="status">{message}</p>}
      {stale && <Button type="button" variant="outline" disabled={working} onClick={() => void reload()}>{t(copy.reload)}</Button>}
    </div>}
    <PlanningPriorities key={`${reloadCount}:${meal?.date ?? ""}:${meal?.slotName ?? ""}`} profile={saved} meal={meal}
      disabled={working || stale} reviewPath={priorityReview ?? undefined} onEdit={() => setMessage("")}
      onSaveBaseline={(weights) => update({ weights })} onSaveTemporary={updateTemporary} />
    <section className="kitchen-card kitchen-food-rules" aria-labelledby="kitchen-food-rules-heading">
      <h2 id="kitchen-food-rules-heading" tabIndex={-1}>{t(copy.foodRules)}</h2>
      <dl className="kitchen-rule-values">
        <div><dt>{t(copy.foodPattern)}</dt><dd>{saved.preset ? foodName(saved.preset) : t(copy.notConfigured)}</dd></div>
        <div><dt>{t(copy.allergies)}</dt><dd>{saved.allergies.length ? list.format(saved.allergies.map(foodName)) : t(copy.noAllergies)}</dd></div>
        <div><dt>{t(copy.excludedGroups)}</dt><dd>{saved.excludedGroups.length ? list.format(saved.excludedGroups.map(foodName)) : t(copy.noGroups)}</dd></div>
        {saved.activeRules.length > 0 && <div><dt>{t(copy.presetRules)}</dt><dd>{list.format(saved.activeRules.map(foodName))}</dd></div>}
      </dl>
      <div className="kitchen-rule-editor">
        <label htmlFor="kitchen-proposed-rule">{t(copy.addRule)}</label>
        <select id="kitchen-proposed-rule" value={selection} disabled={working || stale}
          onChange={(event) => { setSelection(event.target.value); setReview(undefined); setReviewFailed(false); setRuleSaved(false); setMessage(""); }}>
          <option value="">{t(copy.chooseRule)}</option>
          {options.map(({ kind, id }) => <option key={`${kind}:${id}`} value={`${kind}:${id}`}>{t(kind === "allergy" ? copy.allergyOption : copy.groupOption, { food: foodName(id) })}</option>)}
        </select>
        <Button type="button" variant="outline" disabled={working || stale || (!hasRules && !rule)} onClick={() => void checkMeals()}>
          {t(reviewFailed ? copy.retryReview : review ? copy.reviewAgain : copy.reviewMeals)}
        </Button>
      </div>
      {activity === "reviewing" && <p role="status">{t(copy.reviewing)}</p>}
      {reviewFailed && <p className="kitchen-rule-error" role="alert">{t(copy.reviewError)}</p>}
      {review && <div className="kitchen-rule-review">
        <h3 ref={reviewHeading} tabIndex={-1}>{t(copy.ruleReview)}</h3>
        {ruleSaved && <p role="status">{t(copy.ruleSaved)}</p>}
        {review.checkedMeals === 0 && <p>{t(copy.noPlannedMeals)}</p>}
        {review.checkedMeals > 0 && review.findings.length === 0 && <p>{t(copy.noRuleConflicts)}</p>}
        {review.findings.length > 0 && <div className="kitchen-rule-warning">
          <ShieldAlert size={20} aria-hidden="true" />
          <p><strong>{t(copy.ruleReviewNeeded)}</strong>{" "}{t(copy.ruleReviewHelp)}</p>
        </div>}
        {review.findings.length > 0 && <ul aria-label={t(copy.ruleFindings)}>{review.findings.map((meal) => <li key={`${meal.date}/${meal.slot}`}>
          <Link to={planLink(meal.date, meal.slot)}>{meal.name}</Link>
          <p>{t(copy.mealDate, { date: new Intl.DateTimeFormat(locale, { month: "short", day: "numeric" }).format(new Date(`${meal.date}T12:00:00`)), slot: mealSlotLabel(t, meal.slot) })}</p>
          {meal.evidenceUnavailable && <p>{t(copy.recipeEvidenceUnavailable)}</p>}
          {meal.reasons.map((reason) => <p key={`${reason.code}:${reason.rule}`}>
            {t(reason.code === "allergen_evidence_unknown" ? copy.ruleUnknown : copy.ruleConflict, { food: foodName(reason.rule) })}
          </p>)}
        </li>)}</ul>}
        {rule && <div className="kitchen-preferences-actions">
          <Button type="button" disabled={working || stale || reviewFailed} onClick={() => void update({ rule })}>{t(copy.saveRule)}</Button>
          <Button type="button" variant="outline" disabled={working} onClick={() => { setSelection(""); setReview(undefined); }}>{t(copy.keepCurrentRules)}</Button>
        </div>}
      </div>}
      <div className="kitchen-preferences-links">
        <Link to="/setup">{t(copy.editSetup)}</Link>
        <Link to="/nutrition">{t(copy.nutritionTargets)}</Link>
        <Link to="/settings#meal-preferences">{t(copy.learnedPreferences)}</Link>
      </div>
    </section>
    <section className="kitchen-card kitchen-household" aria-labelledby="kitchen-household-heading">
      <h2 id="kitchen-household-heading">{t(copy.householdHeading)}</h2>
      <p id="kitchen-household-help" className="kitchen-preferences-description">{t(copy.householdHelp)}</p>
      <form className="kitchen-rule-editor" onSubmit={(event) => {
        event.preventDefault();
        if (servingsValid && householdServings !== savedServings) void update({ householdServings });
      }}>
        <label htmlFor="kitchen-household-servings">{t(copy.householdServings)}</label>
        <input id="kitchen-household-servings" type="number" inputMode="numeric" min="1" max="2147483647" step="1" required
          aria-describedby="kitchen-household-help" value={requestedServings} disabled={working || stale}
          onChange={(event) => { setServingsInput(event.target.value); setMessage(""); }} />
        <Button type="submit" variant="outline" disabled={working || stale || !servingsValid || householdServings === savedServings}>
          {t(copy.saveHouseholdServings)}
        </Button>
      </form>
    </section>
  </div>;
}
