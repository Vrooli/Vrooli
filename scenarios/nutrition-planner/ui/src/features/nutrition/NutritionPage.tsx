import { NutritionOverview } from "./NutritionOverview";
import { ChartColumn, SlidersHorizontal, Leaf, Timer, Pill } from "lucide-react";
import { FastingSchedules } from "../fasting/FastingSchedules";
import { formatDate } from "../../i18n/format";
import { useEffect, useRef, useState } from "react";
import { Link, useLocation } from "react-router-dom";
import {
  createTarget,
  listIntakes,
  listTargets,
  recordIntake,
  type IntakeEvent,
  type NutritionTarget,
} from "../../api/nutrition";
import {
  createRoutineTemplate,
  generateRoutineOccurrences,
  listRoutineTemplates,
  type RoutineOccurrence,
  type RoutineTemplate,
} from "../../api/routine";
import { ensureWorkspace } from "../../api/workspace";
import { getProfile } from "../../api/profile";
import { ensureReferenceTargets } from "../onboarding/referenceTargets";
import { parsePersonalNutritionProfile } from "../../lib/energyRequirement";
import { readSetup } from "../onboarding/setupDraft";
import { localDateString } from "../../lib/dates";
import { strings } from "../../consts/strings";
import { lowerTargetLabel } from "./targetLabels";
import { useTranslation } from "../../i18n";
import { CoverageTable, NutritionScopeTabs } from "./CoverageTable";
import {
  nutrientName,
  nutrientOptions,
  isNutritionScope,
  scopeDescriptions,
  scopeLabels,
  unitName,
  type NutritionScope,
} from "./nutrients";
import { useCoverage } from "./useCoverage";
import { SupplementSchedules } from "./SupplementSchedules";

const targetScopes: Record<NutritionScope, string> = {
  planned: "planned_day",
  recorded: "recorded_so_far",
  expected: "expected_day",
};

const targetPriorities = {
  preferred: strings.nutritionPage.preferred,
  required: strings.nutritionPage.required,
  informational: strings.nutritionPage.informational,
} as const;

const nutritionScopes = Object.keys(targetScopes).filter(isNutritionScope);
type TargetPriority = keyof typeof targetPriorities;
const priorities = Object.keys(targetPriorities).filter((priority): priority is TargetPriority =>
  Object.keys(targetPriorities).some((candidate) => candidate === priority));

export function NutritionPage() {
  const { t } = useTranslation();
  const { hash, search } = useLocation();
  const sections = [
    ["today", strings.layout.nav.today, ChartColumn],
    ["targets", strings.today.fuel.targets, SlidersHorizontal],
    ["micros", strings.nutritionPage.moreNutrients, Leaf],
    ["fasting", strings.today.board.fasting, Timer],
    ["supplements", strings.week.supplements, Pill],
  ] as const;
  const view = hash === "#nutrition-supplement-intake" ? "supplements" : hash === "#nutrition-routine" ? "targets" :
    sections.find(([id]) => hash === "#nutrition-" + id)?.[0] ?? "today";
  const [targets, setTargets] = useState<NutritionTarget[]>([]);
  const [workspaceId, setWorkspaceId] = useState("");
  const [state, setState] = useState<"loading" | "ready" | "error">("loading");
  const [heightMissing, setHeightMissing] = useState(false);
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);
  const [targetNutrient, setTargetNutrient] = useState<string>("protein");
  const [targetLower, setTargetLower] = useState("");
  const [targetUpper, setTargetUpper] = useState("");
  const [scope, setScope] = useState<NutritionScope>("planned");
  const [targetScope, setTargetScope] = useState<NutritionScope>("planned");
  const [targetPriority, setTargetPriority] = useState<TargetPriority>("preferred");
  const [coverageRevision, setCoverageRevision] = useState(0);
  const today = localDateString();
  const [selectedDate, selectDate] = useState(today);
  const start = new Date(today + "T12:00:00");
  start.setDate(start.getDate() - 7);
  const end = new Date(today + "T12:00:00");
  end.setDate(end.getDate() + 6);
  const coverage = useCoverage(workspaceId, localDateString(start), localDateString(end), undefined, coverageRevision, state === "ready");
  const daily = coverage.days.find(day => (day.date || today) === selectedDate)?.[scope];
  const overview = view === "today" && coverage.state === "ready" && coverage.days.some(day =>
    day.date === today && (coverage.days.length > 1 || day.planned?.nutrients.some(item => item.nutrientId === "energy_kcal")));
  const recent = coverage.days.filter(day => day.date < today)
    .map(day => day.recorded?.nutrients.find(item => item.nutrientId === "energy_kcal"));
  const inRange = recent.filter(item => item?.complete && item.targets[0]?.status === "pass").length;
  const selectedNutrient = nutrientOptions.find(([id]) => id === targetNutrient) ?? nutrientOptions[0];
  const [intakes, setIntakes] = useState<IntakeEvent[]>([]);
  const [intakeAmount, setIntakeAmount] = useState("");
  const [intakeNutrient, setIntakeNutrient] = useState<string>("protein");
  const [intakeDate, setIntakeDate] = useState(today);
  const intakeRequest = useRef<{ id: string; signature: string }>();
  const intakeAmountField = useRef<HTMLInputElement>(null);
  const selectedIntake = nutrientOptions.find(([id]) => id === intakeNutrient) ?? nutrientOptions[0];
  const [correctingIntake, setCorrectingIntake] = useState<IntakeEvent>();
  const [routines, setRoutines] = useState<RoutineTemplate[]>([]);
  const [occurrences, setOccurrences] = useState<RoutineOccurrence[]>([]);
  const [routineSlot, setRoutineSlot] = useState("breakfast");
  const [routineRecipe, setRoutineRecipe] = useState("");
  const [routineQuantity, setRoutineQuantity] = useState("1");
  const [routineStart, setRoutineStart] = useState(localDateString());
  useEffect(() => {
    let mounted = true;
    async function load() {
      const workspace = await ensureWorkspace();
      const [initialTargets, loadedIntakes, loadedRoutines, profile] = await Promise.all([
        listTargets(workspace.id),
        listIntakes(workspace.id),
        listRoutineTemplates(workspace.id),
        getProfile(workspace.id),
      ]);
      if (!mounted) return;
      setWorkspaceId(workspace.id);
      let loadedTargets = initialTargets;
      try {
        const setup = profile?.draftJson ? JSON.parse(profile.draftJson) as { personalNutritionProfile?: { heightCm?: number | string } } : undefined;
        const height = setup?.personalNutritionProfile?.heightCm;
        setHeightMissing(!(typeof height === "number" && height > 0) && !(typeof height === "string" && Number(height) > 0));
        if (profile) {
          const personal = parsePersonalNutritionProfile(readSetup(profile).answers);
          if (personal) {
            await ensureReferenceTargets(workspace.id, personal);
            loadedTargets = await listTargets(workspace.id);
          }
        }
      } catch {
        if (!profile?.draftJson) setHeightMissing(true);
      }
      setTargets(loadedTargets);
      setIntakes(loadedIntakes);
      setRoutines(loadedRoutines);
      setState("ready");
    }
    void load().catch((err: unknown) => {
      if (!mounted) return;
      setError(err instanceof Error ? err.message : strings.nutritionPage.loadFailed);
      setState("error");
    });
    return () => {
      mounted = false;
    };
  }, []);
  useEffect(() => {
    if (state !== "ready" || (hash !== "#nutrition-routine" && hash !== "#nutrition-supplements")) return;
    document.getElementById(hash.slice(1))?.focus();
  }, [hash, state]);
  useEffect(() => {
    if (correctingIntake) intakeAmountField.current?.focus();
  }, [correctingIntake]);
  async function addTarget() {
    setSaving(true);
    setError("");
    try {
      const target = await createTarget({
        workspaceId,
        nutrientId: targetNutrient,
        lower: targetLower.trim() || "unknown",
        upper: targetUpper.trim() || "unknown",
        period: "local_day",
        scope: targetScopes[targetScope],
        enforcement: targetScope === "planned" ? targetPriority : "informational",
        provenance: "user_assertion",
        // Coverage compares local calendar dates stored as UTC date anchors.
        effectiveFrom: `${today}T00:00:00Z`,
      });
      setTargets((current) => [target, ...current]);
      setScope(targetScope);
      setCoverageRevision((current) => current + 1);
      setTargetLower("");
      setTargetUpper("");
    } catch (err) {
      setError(err instanceof Error ? err.message : strings.nutritionPage.targetFailed);
    } finally {
      setSaving(false);
    }
  }

  async function addIntake() {
    if (!intakeAmount.trim()) return;
    setSaving(true);
    setError("");
    try {
      const input = {
        workspaceId,
        date: correctingIntake?.date ?? intakeDate,
        recipeId: correctingIntake?.recipeId,
        recipeRevision: correctingIntake?.recipeRevision,
        nutrientId: correctingIntake?.nutrientId ?? intakeNutrient,
        amount: intakeAmount.trim(),
        unit: correctingIntake?.unit ?? selectedIntake[1],
        correctionOf: correctingIntake?.id,
        reason: correctingIntake ? "user-entered correction" : "user-recorded intake",
      };
      const signature = [
        input.workspaceId,
        input.date,
        input.recipeId,
        input.recipeRevision,
        input.nutrientId,
        input.amount,
        input.unit,
        input.correctionOf,
      ].join("|");
      if (intakeRequest.current?.signature !== signature) {
        intakeRequest.current = { id: crypto.randomUUID(), signature };
      }
      const event = await recordIntake({ ...input, id: intakeRequest.current.id });
      intakeRequest.current = undefined;
      setIntakes((current) => [event, ...current]);
      setScope("recorded");
      setCoverageRevision((current) => current + 1);
      setIntakeAmount("");
      setCorrectingIntake(undefined);
    } catch (err) {
      setError(err instanceof Error ? err.message : strings.nutritionPage.intakeFailed);
    } finally {
      setSaving(false);
    }
  }
  async function addRoutine() {
    if (!routineSlot.trim() || !routineQuantity.trim() || !routineStart) return;
    setSaving(true);
    setError("");
    try {
      const recipeId = routineRecipe.trim();
      const routine = await createRoutineTemplate({
        workspaceId,
        slotName: routineSlot.trim(),
        recipeId,
        quantity: routineQuantity.trim(),
        weekdays: [0, 1, 2, 3, 4, 5, 6],
        startDate: routineStart,
        mode: recipeId ? "fixed" : "open",
        active: true,
      });
      setRoutines((current) => [routine, ...current]);
      setCoverageRevision((current) => current + 1);
      setRoutineRecipe("");
    } catch (err) {
      setError(err instanceof Error ? err.message : strings.nutritionPage.routineFailed);
    } finally {
      setSaving(false);
    }
  }
  async function previewRoutine() {
    setSaving(true);
    setError("");
    try {
      setOccurrences(await generateRoutineOccurrences({ workspaceId, fromDate: today, toDate: today }));
    } catch (err) {
      setError(err instanceof Error ? err.message : strings.nutritionPage.previewFailed);
    } finally {
      setSaving(false);
    }
  }

  return (
    <section aria-labelledby="nutrition-heading" className="nutrition-page flex flex-col gap-4">
      <header>
        <h1 id="nutrition-heading" className="d1">
          {t(strings.week.nutritionView)}
        </h1>
        <p className="say mt-2">{overview && recent.length === 7 && recent.every(item => item?.complete && item.targets.length)
          ? t(strings.nutritionPage.rangeSummary, { days: inRange })
          : t(strings.nutritionPage.goalsDescription)}</p>
      </header>
      <nav className="nutrition-tabs" aria-labelledby="nutrition-heading">
        {sections.map(([id, label, Icon]) => (
          <Link key={id} to={{ search, hash: "#nutrition-" + id }} aria-current={view === id ? "page" : undefined}>
            <Icon size={17} aria-hidden />{t(label)}
          </Link>
        ))}
      </nav>
      {state === "ready" && view === "targets" && heightMissing && <div role="status" className="rounded-lg border border-app-border bg-app-surface p-4">
        <p className="font-medium">{t(strings.nutritionPage.heightMissing)}</p>
        <p className="mt-1 text-sm text-app-muted-foreground">{t(strings.nutritionPage.heightMissingDescription)}</p>
        <Link className="mt-2 inline-block text-sm font-medium underline" to="/setup">{t(strings.nutritionPage.completeProfile)}</Link>
      </div>}
      {state === "loading" && (
        <p role="status" className="rounded border bg-app-surface p-5 text-app-muted-foreground">
          {t(strings.nutritionPage.loadingGoals)}
        </p>
      )}
      {state === "error" && (
        <p role="alert" className="rounded border border-red-200 bg-red-50 p-5 text-red-800">
          {t(error, { defaultValue: error })}
        </p>
      )}
      {state === "ready" && (
        <>
          {error && (
            <p role="alert" className="rounded border border-red-200 bg-red-50 p-4 text-red-800">
              {t(error, { defaultValue: error })}
            </p>
          )}
          {view === "fasting" && <FastingSchedules workspaceId={workspaceId} />}
          {overview && <NutritionOverview days={coverage.days} today={today} selectedDate={selectedDate} selectDate={selectDate} />}
          {view !== "fasting" && view !== "supplements" && <details className="nutrition-evidence" open={!overview}>
            <summary>{t(strings.nutritionPage.dailyCoverage)}</summary>
            <section aria-labelledby="daily-coverage-heading" className="rounded-lg border bg-app-surface p-5">
            <h2 id="daily-coverage-heading" className="font-semibold">
              {selectedDate === today ? t(strings.nutritionPage.dailyCoverage)
                : formatDate(new Date(selectedDate + "T12:00:00"), { dateStyle: "full" })}
            </h2>
            <div className="my-3">
              <NutritionScopeTabs scope={scope} onChange={setScope} />
            </div>
            <p className="mb-3 text-sm text-app-muted-foreground">{t(scopeDescriptions[scope])}</p>
            {coverage.state === "loading" && <p role="status">{t(strings.nutritionPage.loadingCoverage)}</p>}
            {coverage.state === "error" && <p role="status">{t(strings.nutritionPage.coverageUnavailable)}</p>}
            {coverage.state === "ready" &&
              (daily ? (
                <CoverageTable coverage={daily} group={view === "micros" ? "other" : "essentials"} />
              ) : (
                <p role="status">{t(strings.nutritionPage.coverageEmpty)}</p>
              ))}
          </section></details>}
          {view === "targets" && <>
            <form
              className="grid gap-3 rounded-lg border bg-app-surface p-5"
              onSubmit={(event) => {
                event.preventDefault();
                void addTarget();
              }}
            >
              <h2 className="font-semibold">{t(strings.nutritionPage.addTarget)}</h2>
              <label className="grid gap-1">
                {t(strings.nutritionPage.nutrient)}
                <select
                  value={targetNutrient}
                  onChange={(event) => setTargetNutrient(event.target.value)}
                  className="max-w-xs rounded border bg-app-surface p-2"
                >
                  {nutrientOptions.map(([id, unit]) => (
                    <option key={id} value={id}>
                      {nutrientName(t, id)} ({unitName(unit)})
                    </option>
                  ))}
                </select>
              </label>
              <label className="grid gap-1">
                {t(strings.nutritionPage.minimumInput, {
                  nutrient: nutrientName(t, selectedNutrient[0]),
                  unit: unitName(selectedNutrient[1]),
                })}
                <input
                  type="number"
                  min="0"
                  step="any"
                  className="max-w-xs rounded border bg-app-surface p-2"
                  value={targetLower}
                  onChange={(event) => setTargetLower(event.target.value)}
                />
              </label>
              <label className="grid gap-1">
                {t(strings.nutritionPage.maximumInput, {
                  nutrient: nutrientName(t, selectedNutrient[0]),
                  unit: unitName(selectedNutrient[1]),
                })}
                <input
                  type="number"
                  min="0"
                  step="any"
                  className="max-w-xs rounded border bg-app-surface p-2"
                  value={targetUpper}
                  onChange={(event) => setTargetUpper(event.target.value)}
                />
              </label>
              <label className="grid gap-1">
                {t(strings.nutritionPage.applicableScope)}
                <select
                  value={targetScope}
                  onChange={(event) => {
                    const next = nutritionScopes.find((value) => value === event.target.value);
                    if (next) setTargetScope(next);
                  }}
                  className="max-w-xs rounded border bg-app-surface p-2"
                >
                  {nutritionScopes.map((value) => (
                    <option key={value} value={value}>
                      {t(scopeLabels[value])}
                    </option>
                  ))}
                </select>
              </label>
              {targetScope === "planned" ? (
                <label className="grid gap-1">
                  {t(strings.nutritionPage.priority)}
                  <select
                    value={targetPriority}
                    onChange={(event) => {
                      const priority = priorities.find((value) => value === event.target.value);
                      if (priority) setTargetPriority(priority);
                    }}
                    className="max-w-xs rounded border bg-app-surface p-2"
                  >
                    {priorities.map((value) => (
                      <option key={value} value={value}>
                        {t(targetPriorities[value])}
                      </option>
                    ))}
                  </select>
                </label>
              ) : (
                <p className="text-sm text-app-muted-foreground">{t(strings.nutritionPage.trackingTarget)}</p>
              )}
              <button
                type="submit"
                className="min-h-11 w-fit rounded bg-app-primary px-4 font-medium text-app-primary-foreground disabled:opacity-50"
                disabled={saving || (!targetLower.trim() && !targetUpper.trim())}
              >
                {saving ? t(strings.nutritionPage.saving) : t(strings.nutritionPage.saveTarget)}
              </button>
            </form>
            {targets.length === 0 ? (
              <div className="rounded border border-dashed bg-app-surface p-6">
                <h2 className="font-semibold">{t(strings.nutritionPage.noTargets)}</h2>
                <p className="mt-2 text-app-muted-foreground">{t(strings.nutritionPage.noTargetsDescription)}</p>
              </div>
            ) : (
              <ul aria-label={t(strings.nutritionPage.targetList)} className="divide-y rounded-lg border bg-app-surface">
                {targets.map((target) => (
                  <li key={`${target.id}:${target.revision}`} className="p-4">
                    <p className="font-medium text-app-foreground">{nutrientName(t, target.nutrientId)}</p>
                    <p className="mt-1 text-sm text-app-muted-foreground">
                      {target.lower !== "unknown" && lowerTargetLabel(t, target) + " · "}
                      {target.upper !== "unknown" && t(strings.nutritionPage.maximum, { amount: target.upper }) + " · "}
                      {target.scope.replace(/_/g, " ")} · {target.enforcement}
                    </p>
                  </li>
                ))}
              </ul>
            )}
            <section aria-labelledby="nutrition-routine" className="rounded-lg border bg-app-surface p-5">
              <h2 id="nutrition-routine" className="font-semibold" tabIndex={-1}>
                {t(strings.nutritionPage.dailyRoutine)}
              </h2>
              <p className="mt-2 text-sm text-app-muted-foreground">{t(strings.nutritionPage.routineDescription)}</p>
              <label className="mt-4 block text-sm font-medium text-app-foreground" htmlFor="routine-slot">
                {t(strings.nutritionPage.mealSlot)}
              </label>
              <input
                id="routine-slot"
                className="mt-1 min-h-11 rounded border px-3"
                value={routineSlot}
                onChange={(event) => setRoutineSlot(event.target.value)}
              />
              <label className="mt-3 block text-sm font-medium text-app-foreground" htmlFor="routine-recipe">
                {t(strings.nutritionPage.recipeId)}
              </label>
              <input
                id="routine-recipe"
                className="mt-1 min-h-11 rounded border px-3"
                value={routineRecipe}
                onChange={(event) => setRoutineRecipe(event.target.value)}
              />
              <label className="mt-3 block text-sm font-medium text-app-foreground" htmlFor="routine-quantity">
                {t(strings.nutritionPage.quantity)}
              </label>
              <input
                id="routine-quantity"
                className="mt-1 min-h-11 rounded border px-3"
                inputMode="decimal"
                value={routineQuantity}
                onChange={(event) => setRoutineQuantity(event.target.value)}
              />
              <label className="mt-3 block text-sm font-medium text-app-foreground" htmlFor="routine-start">
                {t(strings.nutritionPage.startDate)}
              </label>
              <input
                id="routine-start"
                type="date"
                className="mt-1 min-h-11 rounded border px-3"
                value={routineStart}
                onChange={(event) => setRoutineStart(event.target.value)}
              />
              <div className="mt-4 flex flex-wrap gap-3">
                <button
                  type="button"
                  className="min-h-11 rounded bg-app-primary px-4 font-medium text-app-primary-foreground disabled:opacity-50"
                  onClick={() => void addRoutine()}
                  disabled={saving || !routineSlot.trim() || !routineQuantity.trim() || !routineStart}
                >
                  {t(strings.nutritionPage.saveRoutine)}
                </button>
                <button
                  type="button"
                  className="min-h-11 rounded border px-4 disabled:opacity-50"
                  onClick={() => void previewRoutine()}
                  disabled={saving}
                >
                  {t(strings.nutritionPage.previewToday)}
                </button>
              </div>
              {routines.length > 0 && (
                <ul aria-label={t(strings.nutritionPage.routines)} className="mt-4 divide-y rounded border">
                  {routines.map((routine) => (
                    <li key={`${routine.id}:${routine.revision}`} className="p-3 text-sm">
                      {routine.slotName} · {routine.recipeId || t(strings.nutritionPage.openSlot)} · {routine.quantity} ·{" "}
                      {routine.active ? t(strings.nutritionPage.active) : t(strings.nutritionPage.inactive)}
                    </li>
                  ))}
                </ul>
              )}
              {occurrences.length > 0 && (
                <ul aria-label={t(strings.nutritionPage.routineOccurrences)} className="mt-4 divide-y rounded border">
                  {occurrences.map((occurrence) => (
                    <li
                      key={`${occurrence.templateId}:${occurrence.date}:${occurrence.slotName}`}
                      className="p-3 text-sm"
                    >
                      {occurrence.date} · {occurrence.slotName} ·{" "}
                      {occurrence.recipeId || t(strings.nutritionPage.openSlot)} · {occurrence.quantity}
                    </li>
                  ))}
                </ul>
              )}
            </section>
          </>}
          {view === "today" && <div className="rounded-lg border bg-app-surface p-5">
            <h2 className="font-semibold">{t(strings.nutritionPage.intake)}</h2>
            <p className="mt-2 text-sm text-app-muted-foreground">{t(strings.nutritionPage.intakeDescription)}</p>
            {!correctingIntake && (
              <div className="mt-4 flex flex-wrap gap-4">
                <label className="grid gap-1 text-sm">
                  {t(strings.nutritionPage.intakeNutrient)}
                  <select
                    value={intakeNutrient}
                    onChange={(event) => setIntakeNutrient(event.target.value)}
                    className="min-h-11 rounded border bg-app-surface px-3"
                  >
                    {nutrientOptions.map(([id, unit]) => (
                      <option key={id} value={id}>
                        {nutrientName(t, id)} ({unitName(unit)})
                      </option>
                    ))}
                  </select>
                </label>
                <label className="grid gap-1 text-sm">
                  {t(strings.nutritionPage.intakeDate)}
                  <input
                    type="date"
                    value={intakeDate}
                    max={today}
                    onChange={(event) => setIntakeDate(event.target.value)}
                    className="min-h-11 rounded border bg-app-surface px-3"
                  />
                </label>
              </div>
            )}
            <label className="mt-4 block text-sm font-medium text-app-foreground" htmlFor="intake-amount">
              {correctingIntake
                ? t(strings.nutritionPage.correctAmount, {
                    nutrient: nutrientName(t, correctingIntake.nutrientId),
                    unit: unitName(correctingIntake.unit),
                  })
                : t(strings.nutritionPage.intakeAmount, {
                    nutrient: nutrientName(t, selectedIntake[0]),
                    unit: unitName(selectedIntake[1]),
                  })}
            </label>
            <input
              id="intake-amount"
              ref={intakeAmountField}
              className="mt-1 min-h-11 rounded border px-3"
              inputMode="decimal"
              value={intakeAmount}
              onChange={(event) => setIntakeAmount(event.target.value)}
              placeholder="41.5"
            />
            <button
              type="button"
              className="mt-4 min-h-11 rounded border px-4 disabled:opacity-50"
              onClick={() => void addIntake()}
              disabled={
                saving || intakeAmount.trim() === "" || (!correctingIntake && (!intakeDate || intakeDate > today))
              }
            >
              {correctingIntake ? t(strings.nutritionPage.saveCorrection) : t(strings.nutritionPage.recordIntake)}
            </button>
            {correctingIntake && (
              <button
                type="button"
                className="ml-3 min-h-11 rounded border px-4"
                disabled={saving}
                onClick={() => {
                  setCorrectingIntake(undefined);
                  setIntakeAmount("");
                }}
              >
                {t(strings.nutritionPage.cancelCorrection)}
              </button>
            )}
            {intakes.length > 0 && (
              <ul aria-label={t(strings.nutritionPage.intakeHistory)} className="mt-4 divide-y rounded border">
                {intakes.map((event) => (
                  <li key={event.id} className="flex flex-wrap items-center justify-between gap-2 p-3 text-sm">
                    {event.date} · {nutrientName(t, event.nutrientId)}: {event.amount} {unitName(event.unit)}
                    {intakes.some((other) => other.correctionOf === event.id) ? (
                      <span>{t(strings.nutritionPage.superseded)}</span>
                    ) : (
                      <button
                        type="button"
                        className="rounded border px-3 py-2"
                        aria-label={t(strings.nutritionPage.correctEvent, {
                          nutrient: nutrientName(t, event.nutrientId),
                          date: event.date,
                        })}
                        disabled={saving}
                        onClick={() => {
                          setCorrectingIntake(event);
                          setIntakeAmount(event.amount);
                        }}
                      >
                        {t(strings.nutritionPage.correct)}
                      </button>
                    )}
                  </li>
                ))}
              </ul>
            )}
          </div>}
          {view === "supplements" && <SupplementSchedules
            workspaceId={workspaceId}
            today={today}
            onChange={() => setCoverageRevision((current) => current + 1)}
            onRecord={() => {
              setScope("recorded");
              setCoverageRevision((current) => current + 1);
            }}
          />}
        </>
      )}
    </section>
  );
}
