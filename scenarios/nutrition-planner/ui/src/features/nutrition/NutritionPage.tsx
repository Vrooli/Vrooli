import { useEffect, useRef, useState } from "react";
import { useLocation } from "react-router-dom";
import {
  createTarget,
  listIntakes,
  listTargets,
  recordIntake,
  type IntakeEvent,
  type NutritionTarget,
} from "../../api/nutrition";
import { listCatalogRevisions, type CatalogRevision } from "../../api/catalog";
import { catalogRevisionReference } from "../../lib/supplementNutrition";
import {
  createSupplementSchedule,
  listSupplementSchedules,
  updateSupplementSchedule,
  type SupplementSchedule,
} from "../../api/supplement";
import {
  createRoutineTemplate,
  generateRoutineOccurrences,
  listRoutineTemplates,
  type RoutineOccurrence,
  type RoutineTemplate,
} from "../../api/routine";
import { ensureWorkspace } from "../../api/workspace";
import { localDateString } from "../../lib/dates";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { CoverageTable, NutritionScopeTabs } from "./CoverageTable";
import {
  nutrientName,
  nutrientOptions,
  scopeDescriptions,
  scopeLabels,
  unitName,
  type NutritionScope,
} from "./nutrients";
import { useCoverage } from "./useCoverage";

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

const nutritionScopes = Object.keys(targetScopes) as NutritionScope[];
const priorities = Object.keys(targetPriorities) as Array<keyof typeof targetPriorities>;

export function NutritionPage() {
  const { t } = useTranslation();
  const { hash } = useLocation();
  const [targets, setTargets] = useState<NutritionTarget[]>([]);
  const [workspaceId, setWorkspaceId] = useState("");
  const [state, setState] = useState<"loading" | "ready" | "error">("loading");
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);
  const [targetNutrient, setTargetNutrient] = useState<string>("protein");
  const [targetLower, setTargetLower] = useState("");
  const [targetUpper, setTargetUpper] = useState("");
  const [scope, setScope] = useState<NutritionScope>("planned");
  const [targetScope, setTargetScope] = useState<NutritionScope>("planned");
  const [targetPriority, setTargetPriority] = useState<keyof typeof targetPriorities>("preferred");
  const [coverageRevision, setCoverageRevision] = useState(0);
  const today = localDateString();
  const coverage = useCoverage(workspaceId, today, today, undefined, coverageRevision, state === "ready");
  const daily = coverage.days[0]?.[scope];
  const selectedNutrient = nutrientOptions.find(([id]) => id === targetNutrient) ?? nutrientOptions[0];
  const [intakes, setIntakes] = useState<IntakeEvent[]>([]);
  const [intakeAmount, setIntakeAmount] = useState("");
  const [intakeNutrient, setIntakeNutrient] = useState<string>("protein");
  const [intakeDate, setIntakeDate] = useState(today);
  const intakeRequest = useRef<{ id: string; signature: string }>();
  const intakeAmountField = useRef<HTMLInputElement>(null);
  const selectedIntake = nutrientOptions.find(([id]) => id === intakeNutrient) ?? nutrientOptions[0];
  const [correctingIntake, setCorrectingIntake] = useState<IntakeEvent>();
  const [schedules, setSchedules] = useState<SupplementSchedule[]>([]);
  const [catalog, setCatalog] = useState<CatalogRevision[]>([]);
  const [productRevisionId, setProductRevisionId] = useState("");
  const [supplementDose, setSupplementDose] = useState("");
  const [supplementUnit, setSupplementUnit] = useState("serving");
  const [supplementStart, setSupplementStart] = useState(localDateString());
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
      const [loadedTargets, loadedIntakes, loadedSchedules, loadedRoutines, revisions] = await Promise.all([
        listTargets(workspace.id),
        listIntakes(workspace.id),
        listSupplementSchedules(workspace.id),
        listRoutineTemplates(workspace.id),
        listCatalogRevisions(workspace.id).catch(() => []),
      ]);
      if (!mounted) return;
      setWorkspaceId(workspace.id);
      setTargets(loadedTargets);
      setIntakes(loadedIntakes);
      setSchedules(loadedSchedules);
      setRoutines(loadedRoutines);
      setCatalog(revisions);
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
  async function addSupplement() {
    if (!productRevisionId.trim() || !supplementDose.trim() || !supplementUnit.trim() || !supplementStart) return;
    setSaving(true);
    setError("");
    try {
      const schedule = await createSupplementSchedule({
        workspaceId,
        productRevisionId: productRevisionId.trim(),
        dose: supplementDose.trim(),
        doseUnit: supplementUnit.trim(),
        weekdays: [0, 1, 2, 3, 4, 5, 6],
        startDate: supplementStart,
        confirmed: true,
      });
      setSchedules((current) => [schedule, ...current]);
      setCoverageRevision((current) => current + 1);
      setProductRevisionId("");
      setSupplementDose("");
    } catch (err) {
      setError(err instanceof Error ? err.message : strings.nutritionPage.scheduleFailed);
    } finally {
      setSaving(false);
    }
  }
  async function toggleSupplement(schedule: SupplementSchedule) {
    setSaving(true);
    setError("");
    try {
      const updated = await updateSupplementSchedule({
        workspaceId,
        id: schedule.id,
        expectedRevision: schedule.revision,
        dose: schedule.dose,
        doseUnit: schedule.doseUnit,
        weekdays: schedule.weekdays,
        startDate: schedule.startDate,
        endDate: schedule.endDate,
        paused: !schedule.paused,
        confirmed: schedule.confirmed,
      });
      setSchedules((current) => current.map((item) => (item.id === updated.id ? updated : item)));
      setCoverageRevision((current) => current + 1);
    } catch (err) {
      setError(err instanceof Error ? err.message : strings.nutritionPage.scheduleUpdateFailed);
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
    <section aria-labelledby="nutrition-heading" className="flex flex-col gap-6">
      <header>
        <h1 id="nutrition-heading" className="text-3xl font-semibold text-app-foreground">
          {t(strings.nutritionPage.goals)}
        </h1>
        <p className="mt-2 text-app-muted-foreground">{t(strings.nutritionPage.goalsDescription)}</p>
      </header>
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
          <section aria-labelledby="daily-coverage-heading" className="rounded-lg border bg-app-surface p-5">
            <h2 id="daily-coverage-heading" className="font-semibold">
              {t(strings.nutritionPage.dailyCoverage)}
            </h2>
            <div className="my-3">
              <NutritionScopeTabs scope={scope} onChange={setScope} />
            </div>
            <p className="mb-3 text-sm text-app-muted-foreground">{t(scopeDescriptions[scope])}</p>
            {coverage.state === "loading" && <p role="status">{t(strings.nutritionPage.loadingCoverage)}</p>}
            {coverage.state === "error" && <p role="status">{t(strings.nutritionPage.coverageUnavailable)}</p>}
            {coverage.state === "ready" &&
              (daily ? (
                <CoverageTable coverage={daily} />
              ) : (
                <p role="status">{t(strings.nutritionPage.coverageEmpty)}</p>
              ))}
          </section>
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
          <div className="rounded-lg border bg-app-surface p-5">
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
          </div>
          <section aria-labelledby="nutrition-supplements" className="rounded-lg border bg-app-surface p-5">
            <h2 id="nutrition-supplements" className="font-semibold" tabIndex={-1}>
              {t(strings.nutritionPage.supplementSchedule)}
            </h2>
            <p className="mt-2 text-sm text-app-muted-foreground">{t(strings.nutritionPage.scheduleDescription)}</p>
            <label className="mt-4 block text-sm font-medium text-app-foreground" htmlFor="supplement-product">
              {t(strings.nutritionPage.productRevision)}
            </label>
            <input
              id="supplement-product"
              list="supplement-catalog-options"
              className="mt-1 min-h-11 rounded border px-3"
              value={productRevisionId}
              onChange={(event) => setProductRevisionId(event.target.value)}
            />
            <datalist id="supplement-catalog-options">
              {catalog
                .filter((revision) => revision.productName.trim() !== "")
                .map((revision) => (
                  <option
                    key={`${revision.id}:${revision.revision}`}
                    value={catalogRevisionReference(revision)}
                    label={t(strings.nutritionPage.revisionOption, {
                      name: revision.productName,
                      revision: String(revision.revision),
                    })}
                  />
                ))}
            </datalist>
            <p className="mt-1 text-xs text-slate-500">{t(strings.nutritionPage.revisionHelp)}</p>
            <label className="mt-3 block text-sm font-medium text-app-foreground" htmlFor="supplement-dose">
              {t(strings.nutritionPage.dose)}
            </label>
            <input
              id="supplement-dose"
              className="mt-1 min-h-11 rounded border px-3"
              inputMode="decimal"
              value={supplementDose}
              onChange={(event) => setSupplementDose(event.target.value)}
            />
            <label className="mt-3 block text-sm font-medium text-app-foreground" htmlFor="supplement-unit">
              {t(strings.nutritionPage.doseUnit)}
            </label>
            <input
              id="supplement-unit"
              className="mt-1 min-h-11 rounded border px-3"
              value={supplementUnit}
              onChange={(event) => setSupplementUnit(event.target.value)}
            />
            <label className="mt-3 block text-sm font-medium text-app-foreground" htmlFor="supplement-start">
              {t(strings.nutritionPage.startDate)}
            </label>
            <input
              id="supplement-start"
              type="date"
              className="mt-1 min-h-11 rounded border px-3"
              value={supplementStart}
              onChange={(event) => setSupplementStart(event.target.value)}
            />
            <button
              type="button"
              className="mt-4 min-h-11 rounded bg-app-primary px-4 font-medium text-app-primary-foreground disabled:opacity-50"
              onClick={() => void addSupplement()}
              disabled={
                saving ||
                !productRevisionId.trim() ||
                !supplementDose.trim() ||
                !supplementUnit.trim() ||
                !supplementStart
              }
            >
              {t(strings.nutritionPage.saveSchedule)}
            </button>
            {schedules.length > 0 && (
              <ul aria-label={t(strings.nutritionPage.schedules)} className="mt-4 divide-y rounded border">
                {schedules.map((schedule) => (
                  <li
                    key={`${schedule.id}:${schedule.revision}`}
                    className="flex flex-wrap items-center justify-between gap-3 p-3 text-sm"
                  >
                    <span>
                      {schedule.productRevisionId}: {schedule.dose} {schedule.doseUnit} · {schedule.startDate} ·{" "}
                      {schedule.paused ? t(strings.nutritionPage.paused) : t(strings.nutritionPage.active)}
                    </span>
                    <button
                      type="button"
                      className="min-h-11 rounded border px-3"
                      onClick={() => void toggleSupplement(schedule)}
                      disabled={saving}
                    >
                      {schedule.paused ? t(strings.nutritionPage.resume) : t(strings.nutritionPage.pause)}
                    </button>
                  </li>
                ))}
              </ul>
            )}
          </section>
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
                    {target.lower !== "unknown" && t(strings.nutritionPage.minimum, { amount: target.lower }) + " · "}
                    {target.upper !== "unknown" && t(strings.nutritionPage.maximum, { amount: target.upper }) + " · "}
                    {target.scope.replace(/_/g, " ")} · {target.enforcement}
                  </p>
                </li>
              ))}
            </ul>
          )}
        </>
      )}
    </section>
  );
}
