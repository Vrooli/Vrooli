import { ArrowRight, Check } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { Code, ConnectError } from "@connectrpc/connect";
import type { TFunction } from "i18next";
import type { Profile } from "@vrooli/proto-types/nutrition-planner/v1/profile/profile_pb";

import { applyProfile, getProfile, previewProfile, saveProfileDraft, type ProfileEdit } from "../../api/profile";
import { ensureWorkspace } from "../../api/workspace";
import { strings } from "../../consts/strings";
import { i18n, useTranslation } from "../../i18n";
import { formatList, formatNumber } from "../../i18n/format";
import { equipmentCatalog } from "../kitchen/equipmentCatalog";
import { SavedPlanImpact } from "./SavedPlanImpact";
import { activeAnswers, activeDocument, enteredAllergies, mealSlots, readSetup, type SetupAnswers, type SetupDocument } from "./setupDraft";
import { estimateEnergyRequirement, parseEnergyProfile, parsePersonalNutritionProfile } from "../../lib/energyRequirement";
import { buildFirstWeek } from "./firstWeek";
import { ensureReferenceTargets } from "./referenceTargets";

const copy = strings.setupWizard;
const steps = [copy.foodStep, copy.kitchen, copy.rhythmStep, copy.readyStep];
const appliances = equipmentCatalog.appliances;
const cookware = equipmentCatalog.cookware;
const presets = ["everything", "vegan", "vegetarian", "pescatarian", "plant-forward", "my-own-way"] as const;
const foodGroups = ["animal_products", "milk", "eggs", "meat", "red_meat", "fish", "shellfish"] as const;
const foodLabels = Object.entries(strings.kitchenFood);
const setupOption = "flex min-h-11 items-center gap-2 rounded border border-app-border px-3 py-2 has-[:checked]:border-app-primary has-[:checked]:bg-app-surface-muted";
type MealCounts = Awaited<ReturnType<typeof previewProfile>>;
type PreviewState = { edit: ProfileEdit } & ({ state: "loaded"; counts: MealCounts } | { state: "unavailable" });

function sameRestrictions(current: readonly string[], proposed: readonly string[]) {
  const previous = new Set(current);
  return previous.size === new Set(proposed).size && proposed.every((rule) => previous.has(rule));
}

function foodGroupLabel(t: TFunction, id: string) {
  const key = foodLabels.find(([value]) => value === id)?.[1];
  return key ? t(key) : id.replace(/[_-]/g, " ");
}

function SetupChoices({ answers, stacked = false }: { answers: SetupAnswers; stacked?: boolean }) {
  const { t } = useTranslation();
  const preset = presets.find((item) => item === answers.preset);
  const slots = mealSlots.filter((slot) => answers.mealSlots.includes(slot));
  const allergies = enteredAllergies(answers.allergies);
  const personalProfile = parsePersonalNutritionProfile(answers);
  const energyProfile = parseEnergyProfile(answers);
  const fullKitchenSelected = answers.appliances.length === appliances.length && appliances.every(({ id }) => answers.appliances.includes(id));
  const kitchen = [
    ...(fullKitchenSelected ? [t(copy.fullKitchenAssumed)] : appliances.filter((item) => answers.appliances.includes(item.id)).map((item) => t(item.label))),
    ...cookware.filter((item) => answers.cookware.includes(item.id)).map((item) => t(item.label)),
  ];
  return <dl className={stacked
    ? "grid gap-3 divide-y divide-app-border text-sm [&>div:not(:first-child)]:pt-3"
    : "grid gap-3 rounded-lg border border-app-border bg-app-surface-muted p-3 text-sm sm:grid-cols-3"}>
    <div><dt className="text-app-muted-foreground">{t(copy.foodStep)}</dt><dd>{preset ? t(copy.diets[preset]) : answers.preset}</dd>
      {allergies.length > 0 && <><dt className="mt-2 text-app-muted-foreground">{t(strings.kitchenPreferences.allergies)}</dt><dd>{formatList(allergies)}</dd></>}
      {answers.excludedGroups.length > 0 && <><dt className="mt-2 text-app-muted-foreground">{t(copy.excludedFoodGroups)}</dt><dd>{formatList(answers.excludedGroups.map((id) => foodGroupLabel(t, id)))}</dd></>}
      <dt className="mt-2 text-app-muted-foreground">{t(copy.personalNutrition)}</dt>
      <dd>{energyProfile ? `${formatNumber(estimateEnergyRequirement(energyProfile))} kcal/day` : personalProfile ? t(copy.energyEstimatePending) : t(copy.personalNutritionMissing)}</dd>
    </div>
    <div><dt className="text-app-muted-foreground">{t(copy.kitchen)}</dt><dd>{kitchen.length ? formatList(kitchen) : t(copy.noEquipmentSelected)}</dd></div>
    <div><dt className="text-app-muted-foreground">{t(copy.rhythmStep)}</dt><dd>{formatList((slots.length ? slots : ["dinner"] as const).map((slot) => t(copy.mealLabels[slot])))}
      <br />{t(copy.householdSummary, { amount: formatNumber(Number(answers.householdServings)) })}</dd></div>
  </dl>;
}

function CandidateCounts({ counts }: { counts: MealCounts }) {
  const { t } = useTranslation();
  const labels = strings.setupReady;
  return <dl className="grid grid-cols-3 gap-2 rounded-lg border border-app-border bg-app-surface-muted p-3 text-sm sm:gap-4">
    <div><dt className="text-app-muted-foreground">{t(labels.fits)}:</dt><dd className="font-semibold">{formatNumber(counts.matchingMeals)}</dd></div>
    <div><dt className="text-app-muted-foreground">{t(labels.needsReview)}:</dt><dd className="font-semibold">{formatNumber(counts.needsReviewMeals)}</dd></div>
    <div><dt className="text-app-muted-foreground">{t(labels.excluded)}:</dt><dd className="font-semibold">{formatNumber(counts.excludedMeals)}</dd></div>
  </dl>;
}

function SetupReady({ workspaceId, answers, counts, onEdit, weekState, weekError }: {
  workspaceId: string;
  answers: SetupAnswers;
  counts?: MealCounts;
  onEdit: () => void;
  weekState: "idle" | "building" | "incomplete" | "error";
  weekError: string;
}) {
  const { t } = useTranslation();
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => { heading.current?.focus(); }, []);
  const workspace = new URLSearchParams({ workspace: workspaceId });
  const ready = strings.setupReady;
  const noMatches = counts?.matchingMeals === 0n;
  return <section aria-labelledby="setup-heading" className="mx-auto grid max-w-5xl items-start gap-4 text-app-foreground lg:grid-cols-[1.15fr_1fr]">
    <div className="min-w-0 rounded-xl border border-app-border bg-app-surface p-5 shadow-subtle sm:p-8">
      <div className="mb-4 grid size-12 place-items-center rounded-full bg-app-surface-muted text-app-success"><Check aria-hidden="true" size={24} /></div>
      <h1 id="setup-heading" ref={heading} tabIndex={-1} className="font-display text-3xl">{t(ready.title)}</h1>
      <div role="status" className="mt-2 space-y-3">
        <p className="text-app-muted-foreground">{t(ready.applied)}</p>
        {noMatches && <p className="rounded-md border border-app-border bg-app-surface-muted p-3 text-sm leading-relaxed text-app-muted-foreground">{t(ready.noMatches)}</p>}
      </div>
      <div className="mt-5 grid gap-2 sm:grid-cols-2">
        <Link to={`/meals?${workspace}#meal-name`} className="inline-flex min-h-11 items-center justify-center gap-2 rounded-md bg-app-primary px-4 text-center font-semibold text-app-primary-foreground">
          {t(ready.addMeal)} <ArrowRight aria-hidden="true" className="shrink-0 rtl:rotate-180" size={17} />
        </Link>
        <Link to={`/meals/explore?${workspace}${noMatches ? "&samples=1" : ""}`}
          className="inline-flex min-h-11 items-center justify-center rounded-md border border-app-border px-4 text-center font-medium">{t(noMatches ? ready.examples : ready.explore)}</Link>
        <Link to={`/?${workspace}`} className="inline-flex min-h-11 items-center justify-center text-center font-medium text-app-primary underline sm:col-span-2">{t(ready.today)}</Link>
      </div>
      {weekState === "building" && <p className="mt-4 rounded border border-app-border bg-app-surface-muted p-3 text-sm" role="status">{t(ready.weekBuilding)}</p>}
      {weekState === "incomplete" && <p className="mt-4 rounded border border-app-border bg-app-surface-muted p-3 text-sm" role="alert">{t(ready.weekIncomplete)}</p>}
      {weekState === "error" && <p className="mt-4 rounded border border-app-danger bg-app-surface-muted p-3 text-sm text-app-danger" role="alert">{weekError || t(ready.weekFailed)}</p>}
      {(weekState === "incomplete" || weekState === "error") && <Link className="mt-2 inline-flex min-h-11 items-center font-medium text-app-primary underline" to="/week">{t(ready.openWeek)}</Link>}
    </div>
    <div className="min-w-0 space-y-4 rounded-xl border border-app-border bg-app-surface p-5 shadow-subtle sm:p-8">
      <h2 className="font-display text-2xl">{t(ready.choices)}</h2>
      <SetupChoices answers={answers} stacked />
      {counts && <CandidateCounts counts={counts} />}
      {counts?.savedPlanEligibility && <SavedPlanImpact impact={counts.savedPlanEligibility} workspaceId={workspaceId} />}
      <button type="button" className="min-h-11 text-sm font-medium text-app-primary underline" onClick={onEdit}>{t(ready.edit)}</button>
    </div>
  </section>;
}

export function OnboardingPage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [step, setStep] = useState(0);
  const [workspaceId, setWorkspaceId] = useState("");
  const [profile, setProfile] = useState<Profile>();
  const [savedDocument, setSavedDocument] = useState<SetupDocument>({});
  const [answers, setAnswers] = useState<SetupAnswers>(() => activeAnswers());
  const [savedAnswers, setSavedAnswers] = useState(answers);
  const stepHeading = useRef<HTMLHeadingElement>(null);
  const [status, setStatus] = useState<"loading" | "editing" | "saving" | "saved">("loading");
  const [error, setError] = useState("");
  const [stale, setStale] = useState(false);
  const [preview, setPreview] = useState<PreviewState>();
  const [previewAttempt, setPreviewAttempt] = useState(0);
  const [equipmentPreview, setEquipmentPreview] = useState<PreviewState>();
  const [equipmentPreviewPending, setEquipmentPreviewPending] = useState(false);
  const [mealCounts, setMealCounts] = useState<MealCounts>();
  const [confirmDiscard, setConfirmDiscard] = useState(false);
  const [weekState, setWeekState] = useState<"idle" | "building" | "incomplete" | "error">("idle");
  const [weekError, setWeekError] = useState("");
  const revision = profile?.revision ?? 0n;
  const edit = useMemo<ProfileEdit>(() => ({
    workspaceId, expectedRevision: revision, preset: answers.preset,
    excludedGroups: answers.excludedGroups,
    allergies: enteredAllergies(answers.allergies),
    appliances: answers.appliances, cookware: answers.cookware, tools: profile?.tools ?? [],
    householdServings: Number(answers.householdServings),
    costWeight: answers.cost, effortWeight: answers.effort, varietyWeight: answers.variety,
  }), [answers, profile?.tools, revision, workspaceId]);
  const servings = Number(answers.householdServings);
  const validServings = /^[1-9]\d*$/.test(answers.householdServings) && servings <= 2147483647;
  const energyProfile = parseEnergyProfile(answers);
  const personalNutritionProfile = parsePersonalNutritionProfile(answers);
  // A resumed review may predate nutrition setup. Keep its saved-plan checks
  // available without inventing personal data or accepting a partial entry.
  const legacyReview = step > 0 && profile !== undefined && !savedDocument.personalNutritionProfile &&
    !answers.ageYears && !answers.energySex && !answers.heightCm && !answers.weightKg && !answers.activityLevel;
  const validNutrition = personalNutritionProfile !== undefined || legacyReview;
  const requiresImpact = savedDocument.setupCompleted === true && profile !== undefined && (
    (profile.preset || "vegan") !== edit.preset ||
    !sameRestrictions(profile.allergies, edit.allergies) ||
    !sameRestrictions(profile.excludedGroups, edit.excludedGroups) ||
    !sameRestrictions(profile.appliances, edit.appliances) ||
    !sameRestrictions(profile.cookware, answers.cookware)
  );
  const currentPreview = preview?.edit === edit ? preview : undefined;
  const impact = currentPreview?.state === "loaded" ? currentPreview.counts.savedPlanEligibility : undefined;
  const impactUnavailable = requiresImpact && currentPreview !== undefined && (!impact || impact.unavailable);
  const canApply = currentPreview !== undefined && !impactUnavailable;

  useEffect(() => {
    let mounted = true;
    void ensureWorkspace().then(async (workspace) => {
      const existing = await getProfile(workspace.id).catch((reason: unknown) => {
        if (reason instanceof ConnectError && reason.code === Code.NotFound) return undefined;
        throw reason;
      });
      if (!mounted) return;
      setWorkspaceId(workspace.id);
      setProfile(existing);
      try {
        const setup = readSetup(existing);
        setSavedDocument(setup.saved);
        setAnswers(setup.answers);
        setSavedAnswers(setup.answers);
        setStep(setup.step);
        setStatus(setup.completed && !setup.editing ? "saved" : "editing");
      } catch {
        const active = activeAnswers(existing);
        setAnswers(active);
        setSavedAnswers(active);
        setError(i18n.t(copy.draftUnreadable));
        setStatus("editing");
      }
    }).catch((reason: unknown) => {
      if (mounted) {
        setError(reason instanceof Error ? reason.message : i18n.t(copy.loadFailed));
        setStatus("editing");
      }
    });
    return () => { mounted = false; };
  }, []);

  useEffect(() => { stepHeading.current?.focus(); }, [step]);

  useEffect(() => {
    if (step !== 1 || !workspaceId || stale || !validServings) return;
    let active = true;
    setEquipmentPreviewPending(true);
    void previewProfile(edit).then((counts) => {
      if (active) setEquipmentPreview({ state: "loaded", counts, edit });
    }).catch(() => {
      if (active) setEquipmentPreview({ state: "unavailable", edit });
    }).finally(() => {
      if (active) setEquipmentPreviewPending(false);
    });
    return () => { active = false; };
  }, [edit, step, stale, validServings, workspaceId]);

  useEffect(() => {
    if (step !== 3 || status !== "editing" || !workspaceId || stale || !validServings || !validNutrition) return;
    let active = true;
    setPreview(undefined);
    void previewProfile(edit).then((counts) => {
      if (active) setPreview({ state: "loaded", counts, edit });
    }).catch((reason: unknown) => {
      if (!active) return;
      if (reason instanceof ConnectError && reason.code === Code.Aborted) {
        setStale(true);
        setError(i18n.t(strings.kitchenPreferences.profileChanged));
      } else {
        setPreview({ state: "unavailable", edit });
      }
    });
    return () => { active = false; };
  }, [edit, previewAttempt, stale, status, step, validServings, validNutrition, workspaceId]);

  useEffect(() => {
    if (status !== "saved" || !workspaceId || !validServings || mealCounts) return;
    let active = true;
    void previewProfile(edit).then((counts) => {
      if (active) setMealCounts(counts);
    }).catch(() => {
      // The saved choices remain usable when the current catalog fit is unavailable.
    });
    return () => { active = false; };
  }, [edit, mealCounts, status, validServings, workspaceId]);

  function failSave(reason: unknown) {
    if (reason instanceof ConnectError && reason.code === Code.Aborted) {
      setStale(true);
      setError(t(strings.kitchenPreferences.profileChanged));
    } else {
      setError(reason instanceof Error ? reason.message : t(copy.saveFailed));
    }
    setStatus("editing");
  }

  async function persistStep(destination: number, leaveFor?: string) {
    setStatus("saving");
    setError("");
    try {
      const nextDocument = { ...savedDocument, setupDraft: { ...answers, step: destination } };
      const saved = await saveProfileDraft(workspaceId, JSON.stringify(nextDocument), revision);
      setProfile(saved);
      setSavedDocument(nextDocument);
      setSavedAnswers(answers);
      setPreview(undefined);
      setStep(destination);
      setStatus("editing");
      if (leaveFor) void navigate(leaveFor);
    } catch (reason) {
      failSave(reason);
    }
  }

  async function next() {
    if (!workspaceId || stale || !validNutrition || (step >= 2 && !validServings) || (step === 3 && !canApply)) return;
    if (step < 3) {
      await persistStep(step + 1);
      return;
    }
    setStatus("saving");
    setError("");
    try {
      const nextDocument = { ...activeDocument(savedDocument), step: 3, mealSlots: answers.mealSlots, personalNutritionProfile };
      const result = await applyProfile({
        ...edit, completeSetup: true, setupDraftJson: JSON.stringify(nextDocument),
      });
      setProfile(result.profile);
      setSavedDocument({ ...nextDocument, setupCompleted: true });
      setSavedAnswers(answers);
      setMealCounts({
        matchingMeals: result.matchingMeals,
        needsReviewMeals: result.needsReviewMeals,
        excludedMeals: result.excludedMeals,
        savedPlanEligibility: impact,
      });
      setStatus("saved");
      if (!personalNutritionProfile) return;
      setWeekState("building");
      try {
        await ensureReferenceTargets(workspaceId, personalNutritionProfile);
        const result = await buildFirstWeek(workspaceId, answers.mealSlots.length ? answers.mealSlots : ["dinner"]);
        if (result.created || result.reason === "existing") {
          void navigate("/week", { replace: true });
        } else {
          setWeekState("incomplete");
        }
      } catch (weekFailure) {
        setWeekError(weekFailure instanceof Error ? weekFailure.message : "");
        setWeekState("error");
      }
    } catch (reason) {
      failSave(reason);
    }
  }

  async function discardChanges() {
    setStatus("saving");
    setError("");
    try {
      const committed = activeDocument(savedDocument);
      const saved = savedDocument.setupDraft
        ? await saveProfileDraft(workspaceId, JSON.stringify(committed), revision)
        : profile;
      setProfile(saved);
      setSavedDocument(committed);
      const active = activeAnswers(saved, committed);
      setAnswers(active);
      setSavedAnswers(active);
      setMealCounts(undefined);
      setConfirmDiscard(false);
      setStatus("saved");
    } catch (reason) {
      failSave(reason);
    }
  }

  function cancelEdit() {
    const active = activeAnswers(profile, savedDocument);
    if (savedDocument.setupDraft || JSON.stringify(answers) !== JSON.stringify(active)) {
      setConfirmDiscard(true);
      return;
    }
    setStatus("saved");
  }

  function update<K extends keyof SetupAnswers>(key: K, value: SetupAnswers[K]) {
    setAnswers((current) => ({ ...current, [key]: value }));
  }

  function toggle(key: "excludedGroups" | "appliances" | "cookware" | "mealSlots", option: string) {
    setAnswers((current) => {
      const selected = current[key];
      const removing = selected.includes(option);
      if (key === "appliances" && removing && selected.length === 1) return current;
      return { ...current, [key]: removing ? selected.filter((value) => value !== option) : [...selected, option] };
    });
  }

  if (status === "saved") {
    return <SetupReady workspaceId={workspaceId} answers={answers} counts={mealCounts} weekState={weekState} weekError={weekError} onEdit={() => {
      setStep(0);
      setStatus("editing");
    }} />;
  }

  const busy = status === "loading" || status === "saving";
  const weights = [
    ["cost", copy.cost],
    ["effort", copy.effort],
    ["variety", copy.variety],
  ] as const;
  const actions = [copy.nextKitchen, copy.nextRhythm, copy.reviewChoices, copy.apply];
  const workspace = new URLSearchParams({ workspace: workspaceId });
  const explore = `/meals/explore?${workspace}`;
  const draftHasChanges = JSON.stringify(answers) !== JSON.stringify(savedAnswers);
  const excludedGroupOptions = [...new Set([
    ...foodGroups, ...(profile?.excludedGroups ?? []), ...savedAnswers.excludedGroups, ...answers.excludedGroups,
  ])];

  return <section aria-labelledby="setup-heading" className="mx-auto flex max-w-5xl flex-col gap-5 text-app-foreground">
    <header>
      <h1 id="setup-heading" className="font-display text-4xl text-app-foreground">{t(copy.title)}</h1>
      <p className="mt-2 text-app-muted-foreground">{t(copy.draft)}</p>
    </header>
    <div className="grid items-start gap-4 md:grid-cols-[13rem_minmax(0,1fr)]">
      <ol aria-label={t(copy.steps)} className="grid grid-cols-4 overflow-hidden rounded-lg border border-app-border bg-app-surface md:grid-cols-1">
        {steps.map((label, index) => <li key={label} aria-current={index === step ? "step" : undefined}
          className={`p-2 text-center text-xs sm:text-sm md:p-4 md:text-start ${index === step ? "bg-app-surface-muted font-semibold text-app-primary" : "text-app-muted-foreground"}`}>
          <span className="block text-xs tabular-nums md:inline md:me-2">{index + 1}</span>{t(label)}
        </li>)}
      </ol>
      <div className="min-w-0 rounded-lg border border-app-border bg-app-surface p-4 shadow-subtle sm:p-6">
        <h2 ref={stepHeading} tabIndex={-1} className="mb-4 font-display text-2xl">{t(steps[step] ?? copy.foodStep)}</h2>
        {step === 0 && <>
          <fieldset disabled={busy}>
            <legend className="font-semibold">{t(copy.patternQuestion)}</legend>
            <div className="mt-2 grid gap-2 sm:grid-cols-2">{presets.map((value) => <label key={value} className={setupOption}>
              <input type="radio" className="accent-app-primary" name="preset" value={value} checked={answers.preset === value} onChange={() => update("preset", value)} />
              {t(copy.diets[value])}
            </label>)}</div>
          </fieldset>
          <div className="mt-4">
            <label className="font-semibold" htmlFor="setup-allergies">{t(copy.allergyQuestion)}</label>
            <input id="setup-allergies" disabled={busy} value={answers.allergies} onChange={(event) => update("allergies", event.target.value)}
              className="mt-2 min-h-11 w-full rounded border border-app-border bg-app-background px-3" placeholder={t(copy.allergyExample)} />
            <p className="mt-2 text-sm text-app-muted-foreground">{t(copy.allergyHelp)}</p>
          </div>
          <fieldset className="mt-5 grid gap-3" disabled={busy}>
            <legend className="font-semibold">{t(copy.personalNutrition)}</legend>
            <p className="text-sm text-app-muted-foreground">{t(copy.personalNutritionHelp)}</p>
            <div className="grid gap-3 sm:grid-cols-2">
              <label className="grid gap-1 text-sm">{t(copy.ageYears)}
                <input type="number" min="19" max="100" step="1" value={answers.ageYears} onChange={(event) => update("ageYears", event.target.value)} className="min-h-11 rounded border border-app-border bg-app-background px-3" />
              </label>
              <label className="grid gap-1 text-sm">{t(copy.energySex)}
                <select value={answers.energySex} onChange={(event) => update("energySex", event.target.value)} className="min-h-11 rounded border border-app-border bg-app-background px-3">
                  <option value="">{t(copy.chooseOne)}</option><option value="male">{t(copy.male)}</option><option value="female">{t(copy.female)}</option>
                </select>
              </label>
              <label className="grid gap-1 text-sm">{t(copy.heightCm)}
                <input type="number" min="120" max="240" step="0.1" value={answers.heightCm} onChange={(event) => update("heightCm", event.target.value)} className="min-h-11 rounded border border-app-border bg-app-background px-3" />
              </label>
              <label className="grid gap-1 text-sm">{t(copy.weightKg)}
                <input type="number" min="35" max="300" step="0.1" value={answers.weightKg} onChange={(event) => update("weightKg", event.target.value)} className="min-h-11 rounded border border-app-border bg-app-background px-3" />
              </label>
              <label className="grid gap-1 text-sm sm:col-span-2">{t(copy.activityLevel)}
                <select value={answers.activityLevel} onChange={(event) => update("activityLevel", event.target.value)} className="min-h-11 rounded border border-app-border bg-app-background px-3">
                  <option value="">{t(copy.chooseOne)}</option>
                  <option value="inactive">{t(copy.inactive)}</option><option value="low_active">{t(copy.lowActive)}</option>
                  <option value="active">{t(copy.active)}</option><option value="very_active">{t(copy.veryActive)}</option>
                </select>
              </label>
            </div>
            {energyProfile
              ? <p role="status" className="rounded border border-app-border bg-app-surface-muted p-3 text-sm">{t(copy.energyEstimate, { calories: formatNumber(estimateEnergyRequirement(energyProfile)) })}</p>
              : personalNutritionProfile && <p role="status" className="rounded border border-app-border bg-app-surface-muted p-3 text-sm">{t(copy.energyEstimatePending)}</p>}
            <p className="text-xs text-app-muted-foreground">
              <a className="underline" href="https://www.nationalacademies.org/read/26818/chapter/7" target="_blank" rel="noreferrer">{t(copy.energySource)}</a>
              {" · "}<a className="underline" href="https://cdn.realfood.gov/DGA.pdf" target="_blank" rel="noreferrer">{t(copy.proteinSource)}</a>
            </p>
          </fieldset>
          <fieldset className="mt-5" disabled={busy}>
            <legend className="font-semibold">{t(copy.excludedFoodGroups)}</legend>
            <p className="mt-1 text-sm text-app-muted-foreground">{t(copy.excludedFoodGroupsHelp)}</p>
            <div className="mt-2 grid grid-cols-2 gap-2 sm:grid-cols-3">{excludedGroupOptions.map((id) => <label key={id} className={setupOption}>
              <input type="checkbox" className="accent-app-primary" checked={answers.excludedGroups.includes(id)} onChange={() => toggle("excludedGroups", id)} />
              {foodGroupLabel(t, id)}
            </label>)}</div>
          </fieldset>
        </>}
        {step === 1 && <>
          <fieldset disabled={busy}>
            <legend className="font-semibold">{t(copy.kitchenQuestion)}</legend>
            <div className="mt-2 grid gap-2 sm:grid-cols-2">{appliances.map(({ id, label }) => <label key={id} className={setupOption}>
              <input type="checkbox" className="accent-app-primary" checked={answers.appliances.includes(id)}
                disabled={busy || (answers.appliances.length === 1 && answers.appliances.includes(id))}
                onChange={() => toggle("appliances", id)} />
              {t(label)}
            </label>)}</div>
            <p className="mt-2 text-sm text-app-muted-foreground">{t(copy.noAppliances)}</p>
            <div className="mt-3 min-h-16" role="status" aria-live="polite" aria-busy={equipmentPreviewPending}>
              {equipmentPreview?.state === "loaded"
                ? <CandidateCounts counts={equipmentPreview.counts} />
                : equipmentPreview?.state === "unavailable" && !equipmentPreviewPending
                  ? <p className="text-sm text-app-muted-foreground">{t(copy.previewUnavailable)}</p>
                  : <p className="text-sm text-app-muted-foreground">{t(copy.previewLoading)}</p>}
              {equipmentPreview?.state === "loaded" && equipmentPreviewPending &&
                <p className="mt-1 text-xs text-app-muted-foreground">{t(copy.previewLoading)}</p>}
            </div>
          </fieldset>
          <fieldset className="mt-4" disabled={busy}>
            <legend className="font-semibold">{t(copy.cookwareLabel)}</legend>
            <div className="mt-2 grid gap-2 sm:grid-cols-2">{cookware.map(({ id, label }) => <label key={id} className={setupOption}>
              <input type="checkbox" className="accent-app-primary" checked={answers.cookware.includes(id)} onChange={() => toggle("cookware", id)} />
              {t(label)}
            </label>)}</div>
          </fieldset>
        </>}
        {step === 2 && <>
          <div className="mb-5">
            <label className="font-semibold" htmlFor="setup-servings">{t(strings.kitchenPreferences.householdServings)}</label>
            <input id="setup-servings" value={answers.householdServings} disabled={busy} required min={1} step={1} type="number"
              className="ms-3 min-h-11 w-24 rounded border border-app-border bg-app-background px-3"
              aria-invalid={!validServings} aria-describedby="setup-servings-hint" onChange={(event) => update("householdServings", event.target.value)} />
            <p id="setup-servings-hint" className="mt-2 text-sm text-app-muted-foreground">{t(strings.kitchenPreferences.householdHelp)}</p>
          </div>
          <fieldset disabled={busy}>
            <legend className="font-semibold">{t(copy.mealQuestion)}</legend>
            <p className="mt-1 text-sm text-app-muted-foreground">{t(copy.mealHelp)}</p>
            <div className="mt-2 grid gap-2 sm:grid-cols-3">{mealSlots.map((value) => <label key={value} className={setupOption}>
              <input type="checkbox" className="accent-app-primary" checked={answers.mealSlots.includes(value)} onChange={() => toggle("mealSlots", value)} />{t(copy.mealLabels[value])}
            </label>)}</div>
          </fieldset>
          <fieldset className="mt-5" disabled={busy}>
            <legend className="font-semibold">{t(copy.priorityQuestion)}</legend>
            <div className="mt-3 grid gap-3">{weights.map(([key, label]) => <label key={key} className="grid gap-1 text-sm">
              {t(label)} · {formatNumber(answers[key] * 100, { maximumFractionDigits: 0 })}
              <input type="range" className="accent-app-primary" min="0" max="1" step="0.01" value={answers[key]} onChange={(event) => update(key, Number(event.target.value))} />
            </label>)}</div>
            <p className="mt-3 text-sm text-app-muted-foreground">{t(copy.priorityHelp)}</p>
          </fieldset>
        </>}
        {step === 3 && <div className="space-y-3">
          <SetupChoices answers={answers} />
          <div role="status">
            {currentPreview?.state === "loaded"
              ? <CandidateCounts counts={currentPreview.counts} />
              : <p className="text-sm text-app-muted-foreground">{t(currentPreview?.state === "unavailable" ? copy.previewUnavailable : copy.previewLoading)}</p>}
          </div>
          {impact && <SavedPlanImpact impact={impact} />}
          {impactUnavailable && <div className="rounded-lg border border-app-border bg-app-surface-muted p-3">
            <p role="status" className="text-sm">{t(strings.setupPlanImpact.unavailable)}</p>
            <button type="button" disabled={busy || stale} className="min-h-11 text-app-primary underline" onClick={() => {
              setPreview(undefined);
              setPreviewAttempt((current) => current + 1);
            }}>{t(strings.setupPlanImpact.retry)}</button>
          </div>}
        </div>}
        {error && <p role="alert" className="mt-5 rounded border border-app-danger bg-app-surface-muted p-3 text-sm">
          {error}{stale && <button type="button" className="ms-2 min-h-11 underline" onClick={() => window.location.reload()}>{t(strings.kitchenPreferences.reload)}</button>}
        </p>}
        <div className="mt-6 flex flex-wrap items-center justify-between gap-2">
          {step > 0 && <button type="button" className="min-h-11 rounded border border-app-border px-4 disabled:opacity-60"
            disabled={busy || stale} onClick={() => void persistStep(step - 1)}>{t(copy.back)}</button>}
          {!savedDocument.setupCompleted && workspaceId && <Link className="inline-flex min-h-11 items-center text-app-primary underline" to={explore}
            onClick={(event) => {
              if (busy || (draftHasChanges && !event.ctrlKey && !event.metaKey && !event.altKey && !event.shiftKey)) {
                event.preventDefault();
                if (!busy && !stale) void persistStep(step, explore);
              }
            }}>{t(copy.exploreFirst)}</Link>}
          {savedDocument.setupCompleted === true && <button type="button" className="min-h-11 text-app-primary underline"
            onClick={cancelEdit} disabled={busy || stale}>{t(copy.cancelEdit)}</button>}
          <button type="button" className="ms-auto min-h-11 rounded bg-app-primary px-4 font-medium text-app-primary-foreground disabled:opacity-60"
            disabled={busy || !workspaceId || stale || (step === 0 && !validNutrition) || (step >= 2 && !validServings) || (step === 3 && !canApply)}
            onClick={() => void next()}>{t(status === "saving" ? (step === 3 ? copy.applying : copy.saving) : (actions[step] ?? copy.apply))}</button>
        </div>
        {confirmDiscard && <section className="mt-3 rounded border border-app-border bg-app-surface-muted p-3" aria-label={t(copy.discardTitle)}>
          <p>{t(copy.discardTitle)}</p>
          <div className="flex flex-wrap gap-3">
            <button type="button" className="min-h-11 text-app-primary underline" onClick={() => setConfirmDiscard(false)}>{t(copy.keepEditing)}</button>
            <button type="button" className="min-h-11 text-app-danger underline" disabled={busy || stale} onClick={() => void discardChanges()}>{t(copy.discard)}</button>
          </div>
        </section>}
      </div>
    </div>
  </section>;
}
