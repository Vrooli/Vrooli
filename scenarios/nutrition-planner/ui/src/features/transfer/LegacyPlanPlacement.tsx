import { strings } from "../../consts/strings";
import { i18n, useTranslation } from "../../i18n";
import { useState, type FormEvent } from "react";
import { Link } from "react-router-dom";
import { applyPlan, exploreRecipes, generatePlan, getPlan, type PlanDraft } from "../../api/planning";
import { localDateString } from "../../lib/dates";

const copy = strings.transfer.placement;

export interface LegacyPlanPlacementProps {
  workspaceId: string;
  plan: (string | null)[];
  names: ReadonlyMap<string, string>;
  busy: boolean;
  setBusy: (value: boolean) => void;
}

interface ReviewedDay {
  date: string;
  name: string;
  status: string;
}

interface PlacementPreview {
  start: string;
  slot: MealSlot;
  portions: string;
  days: ReviewedDay[];
  draft?: PlanDraft;
}

const mealSlots = ["breakfast", "lunch", "dinner", "snack"] as const;
type MealSlot = (typeof mealSlots)[number];
const mealSlotLabels = { breakfast: copy.breakfast, lunch: copy.lunch, dinner: copy.dinner, snack: copy.snack } satisfies Record<MealSlot, string>;

export function LegacyPlanPlacement({ workspaceId, plan, names, busy, setBusy }: LegacyPlanPlacementProps) {
  const { t } = useTranslation();
  const [start, setStart] = useState("");
  const [slot, setSlot] = useState<MealSlot | "">("");
  const [portions, setPortions] = useState("1");
  const [preview, setPreview] = useState<PlacementPreview>();
  const [saved, setSaved] = useState<{ start: string; count: number }>();
  const [error, setError] = useState("");

  async function review(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setPreview(undefined);
    setSaved(undefined);
    setError("");
    const dates = weekDates(start);
    const through = dates?.[6];
    const quantity = Number(portions);
    if (!dates || !through || !slot || !/^(0|[1-9]\d*)(\.\d+)?$/.test(portions) || !Number.isFinite(quantity) || quantity <= 0) {
      setError(t(copy.invalidInput));
      return;
    }
    setBusy(true);
    try {
      const current = await getPlan({ workspaceId, fromDate: start, toDate: through }, { fresh: true });
      const savedDates = new Set([
        ...current.draft.occurrences.map((item) => item.date),
        ...current.draft.unresolved.map((item) => item.date),
      ]);
      const choices = dates.flatMap((date, index) => {
        const id = plan[index];
        return id ? [{ date, id, name: names.get(id) }] : [];
      });
      const reviewable = choices.filter((choice) => choice.name && !savedDates.has(choice.date));
      const assessments = await Promise.all(reviewable.map(async (choice) => {
        const fit = await exploreRecipes(workspaceId, choice.date, slot);
        if (fit.planRevision !== current.draft.currentRevision) {
          throw new Error(t(copy.planChanged));
        }
        const candidate = fit.candidates.find((item) => item.recipeId === choice.id);
        const blocked = fit.blockingReasons.find((reason) => reason.reference === choice.id || reason.reference === `recipe.meal_slots.${choice.id}`);
        return [choice.date, { candidate, explanation: blocked?.message }] as const;
      }));
      const fitByDate = new Map(assessments);
      const eligibleForReview = reviewable.filter(({ date }) => fitByDate.get(date)?.candidate);
      async function generateFor(selected: typeof eligibleForReview) {
        const draft = await generatePlan({
          workspaceId, dates: selected.map(({ date }) => date),
          mealSlots: selected.map(({ date, id }) => ({ date, slotName: slot, mode: "fixed", quantity: portions, lockedRecipeId: id })),
        });
        if (draft.currentRevision !== current.draft.currentRevision) {
          throw new Error(t(copy.planChanged));
        }
        return draft;
      }
      const proposed = eligibleForReview.length > 0 ? await generateFor(eligibleForReview) : undefined;
      const approvedDates = new Set<string>();
      const days = choices.map(({ date, id, name }): ReviewedDay => {
        if (savedDates.has(date)) return { date, name: name ?? id, status: t(copy.skipped, { reason: t(copy.occupied) }) };
        if (!name) return { date, name: id, status: t(copy.skipped, { reason: t(copy.missingRecipe) }) };
        const fit = fitByDate.get(date);
        if (!fit?.candidate) {
          return { date, name, status: t(copy.skipped, { reason: fit?.explanation ?? t(copy.reviewEvidence) }) };
        }
        const result = reviewGeneratedChoice(proposed, date, slot, id, fit.candidate.recipeRevision);
        if (!result.meal) {
          return { date, name, status: t(copy.skipped, { reason: result.explanation }) };
        }
        approvedDates.add(date);
        return { date, name: result.meal.recipeName || name, status: t(copy.ready) };
      });
      const selected = eligibleForReview.filter(({ date }) => approvedDates.has(date));
      // Generate again when a date is dropped so the native impact reference
      // covers exactly the dates that will be applied.
      const draft = selected.length === 0 ? undefined :
        selected.length === eligibleForReview.length ? proposed : await generateFor(selected);
      if (draft && (draft.occurrences.length !== selected.length || draft.unresolved.length > 0 ||
        selected.some(({ date, id }) => !reviewGeneratedChoice(draft, date, slot, id, fitByDate.get(date)?.candidate?.recipeRevision).meal))) {
        throw new Error(t(copy.proposalChanged));
      }
      setPreview({ start, slot, portions, days, draft });
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(copy.reviewFailed));
    } finally {
      setBusy(false);
    }
  }

  async function save() {
    if (!preview?.draft) return;
    setBusy(true);
    setError("");
    try {
      await applyPlan({ workspaceId, expectedRevision: preview.draft.currentRevision, draft: preview.draft });
      setSaved({ start: preview.start, count: preview.draft.occurrences.length });
      setPreview(undefined);
    } catch (cause) {
      // A retry must compare the current plan again before applying any dates.
      setPreview(undefined);
      const reason = cause instanceof Error ? cause.message : t(copy.saveFailed);
      setError(t(copy.reviewAgain, { reason }));
    } finally {
      setBusy(false);
    }
  }

  function discardReview() {
    setPreview(undefined);
    setSaved(undefined);
    setError("");
  }

  return <div className="space-y-3 rounded-md border border-app-border p-4">
    <h3 className="font-medium">{t(copy.title)}</h3>
    <p className="text-sm text-app-muted-foreground">{t(copy.description)}</p>
    <form className="flex flex-wrap items-end gap-3" onSubmit={(event) => void review(event)}>
      <label className="grid gap-1 text-sm font-medium">{t(copy.startDate)}
        <input type="date" className="min-h-11 rounded border border-app-border bg-app-surface px-2" required value={start} disabled={busy}
          onChange={(event) => { setStart(event.target.value); discardReview(); }} />
      </label>
      <label className="grid gap-1 text-sm font-medium">{t(copy.mealSlot)}
        <select className="min-h-11 rounded border border-app-border bg-app-surface px-2" required value={slot} disabled={busy}
          onChange={(event) => { setSlot(mealSlots.find((option) => option === event.target.value) ?? ""); discardReview(); }}>
          <option value="">{t(copy.chooseSlot)}</option>
          {mealSlots.map((option) => <option value={option} key={option}>{t(mealSlotLabels[option])}</option>)}
        </select>
      </label>
      <label className="grid gap-1 text-sm font-medium">{t(copy.portions)}
        <input className="min-h-11 w-24 rounded border border-app-border bg-app-surface px-2" inputMode="decimal" required value={portions} disabled={busy}
          onChange={(event) => { setPortions(event.target.value); discardReview(); }} />
      </label>
      <button className="min-h-11 rounded border border-app-border px-4" type="submit" disabled={busy}>{t(copy.review)}</button>
    </form>
    {preview && <div className="space-y-2 border-t border-app-border pt-3">
      <h4 className="font-medium">{t(copy.reviewTitle)}</h4>
      <p className="text-sm text-app-muted-foreground">{t(copy.reviewSummary, { portions: preview.portions, slot: t(mealSlotLabels[preview.slot]).toLocaleLowerCase() })}</p>
      <ul className="grid gap-2 text-sm sm:grid-cols-2">
        {preview.days.map(({ date, name, status }) => <li className="rounded bg-app-surface-muted p-2" key={date}>
          <span className="block font-medium">{t(copy.dayRecipe, { date, recipe: name })}</span>
          <span className="text-app-muted-foreground">{status}</span>
        </li>)}
      </ul>
      {preview.draft && <button type="button" className="min-h-11 rounded bg-app-primary px-4 font-medium text-app-primary-foreground"
        disabled={busy} onClick={() => void save()}>{t(copy.save)}</button>}
    </div>}
    {saved && <p role="status" className="text-sm text-app-muted-foreground">
      {t(saved.count === 1 ? copy.savedSingle : copy.savedMultiple, { count: saved.count })} <Link className="underline" to={`/week?start=${saved.start}`}>{t(copy.openWeek)}</Link>
    </p>}
    {error && <p role="alert" className="text-sm text-app-danger">{error}</p>}
  </div>;
}

function reviewGeneratedChoice(draft: PlanDraft | undefined, date: string, slot: string, id: string, revision: bigint | undefined) {
  const gap = draft?.unresolved.find((item) => item.date === date && (!item.slotName || item.slotName === slot));
  if (gap) return { explanation: gap.message };
  if (draft?.nutritionFit?.some((day) => day.date === date && day.status === "required_conflict")) {
    return { explanation: i18n.t(copy.nutritionConflict) };
  }
  const meal = draft?.occurrences.find((item) => item.date === date && item.slotName === slot && item.recipeId === id);
  if (!meal?.recipeRevision || BigInt(meal.recipeRevision) !== revision || meal.leftoverSourceDate) {
    return { explanation: i18n.t(copy.insufficientEvidence) };
  }
  return { meal };
}

function weekDates(start: string): string[] | undefined {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(start)) return;
  const date = new Date(`${start}T12:00:00`);
  if (Number.isNaN(date.getTime()) || localDateString(date) !== start) return;
  return Array.from({ length: 7 }, (_, day) => {
    const next = new Date(date);
    next.setDate(next.getDate() + day);
    return localDateString(next);
  });
}
