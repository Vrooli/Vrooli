import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { consumeInventoryBatchPortion, listInventoryBatches, listInventoryEvents, undoInventoryBatchPortion, type InventoryBatch, type InventoryEvent } from "../../api/inventory";
import { getPlan, type PlanOccurrence } from "../../api/planning";
import { ensureWorkspace } from "../../api/workspace";
import { isPlannedCookSession } from "../../lib/prepLinks";

export function LeftoverReview({ date, slot, returnPath }: { date: string; slot: string; returnPath: string }) {
  const { t } = useTranslation();
  const [loaded, setLoaded] = useState<{ workspaceId: string; meal?: PlanOccurrence; batches: InventoryBatch[]; events: InventoryEvent[] }>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    let current = true;
    void load(date, slot).then((result) => { if (current) setLoaded(result); })
      .catch((err: unknown) => { if (current) setError(err instanceof Error ? err.message : "Unable to review prepared portions."); });
    return () => { current = false; };
  }, [date, slot]);

  const meal = loaded?.meal;
  const prepQuantity = meal?.householdQuantity ?? meal?.quantity;
  const prefix = ["plan-portion", date, encodeURIComponent(slot)].join(":");
  const completions = new Map(loaded?.events.map((event) => [event.id, event]));
  let cycle = 0;
  while (completions.has(prefix + ":serve:" + cycle) && completions.has(prefix + ":undo:" + cycle)) cycle++;
  const savedServing = completions.get(prefix + ":serve:" + cycle);

  async function changePortion(kind: "serve" | "undo", batch?: InventoryBatch) {
    if (!loaded || busy) return;
    const amount = kind === "undo" ? savedServing?.amount : prepQuantity;
    const unit = kind === "undo" ? savedServing?.unit : batch?.unit;
    const batchId = kind === "undo" ? savedServing?.batchId : batch?.id;
    const recipeId = kind === "undo" ? savedServing?.recipeId : meal?.recipeId;
    if (!amount || !batchId || !unit) return;
    setBusy(true);
    setError("");
    try {
      const perform = kind === "undo" ? undoInventoryBatchPortion : consumeInventoryBatchPortion;
      await perform({ workspaceId: loaded.workspaceId, eventId: prefix + ":" + kind + ":" + cycle, batchId, amount, unit, recipeId });
      setLoaded(await load(date, slot));
    } catch (err) {
      setError(err instanceof Error ? err.message : "Unable to update the prepared portion.");
    } finally {
      setBusy(false);
    }
  }

  return <section className="groceries-page flex flex-col gap-6" aria-labelledby="leftover-review-heading">
    <header className="groceries-heading"><div><p>{date} · {slot}</p><h1 id="leftover-review-heading">Prepared portion</h1></div><Link to={returnPath}>Back to plan</Link></header>
    <article className="groceries-ledger-card space-y-3">
      {error && <p role="alert">{error}</p>}
      {!loaded && !error && <p role="status">Looking up the saved batch…</p>}
      {savedServing && <div>
        <p role="status">{savedServing.amount} {savedServing.unit} taken from prepared stock.</p>
        <p>Record the meal in Today when you want it counted in nutrition.</p>
        <button className="week-quiet-button" type="button" disabled={busy} onClick={() => void changePortion("undo")}>Undo portion</button>
      </div>}
      {loaded && !savedServing && (!meal?.leftoverSourceDate || !meal.leftoverSourceSlot
        ? <p>This saved meal has no leftover link. Review the current plan.</p>
        : <>
          <h2 className="font-semibold">{meal.recipeName}</h2>
          <p>{meal.householdQuantity
            ? t(strings.household.fromSource, { amount: meal.householdQuantity, date: meal.leftoverSourceDate, slot: meal.leftoverSourceSlot })
            : `${prepQuantity} planned portion${prepQuantity === "1" ? "" : "s"} from ${meal.leftoverSourceDate} · ${meal.leftoverSourceSlot}.`}</p>
          {loaded.batches.length ? <ul aria-label="Prepared batches from the source meal" className="divide-y">
            {loaded.batches.map((batch) => <li className="flex flex-wrap items-center justify-between gap-2 py-3" key={batch.id}>
              <span>{batch.availableAmount} {batch.unit} available · {batch.yieldAmount} {batch.unit} measured</span>
              <button className="week-quiet-button" type="button" disabled={busy || !prepQuantity || Number(batch.availableAmount) < Number(prepQuantity)} onClick={() => void changePortion("serve", batch)}>Take {prepQuantity} {batch.unit}</button>
            </li>)}
          </ul> : <p>The source meal has no confirmed batch yet. Open its recipe from the plan and confirm the measured yield after cooking.</p>}
        </>)}
    </article>
  </section>;
}

async function load(date: string, slot: string) {
  const workspace = await ensureWorkspace();
  const [plan, batches, events] = await Promise.all([
    getPlan({ workspaceId: workspace.id, fromDate: date, toDate: date }),
    listInventoryBatches(workspace.id),
    listInventoryEvents(workspace.id),
  ]);
  const meal = plan.draft.occurrences.find((item) => (item.slotName ?? "meal") === slot);
  const sourceDate = meal?.leftoverSourceDate;
  const sourceSlot = meal?.leftoverSourceSlot;
  return {
    workspaceId: workspace.id, meal, events,
    batches: sourceDate && sourceSlot ? batches.filter((batch) =>
      batch.recipeId === meal.recipeId && batch.recipeRevision === BigInt(meal.recipeRevision ?? 0) &&
      batch.id.startsWith("cook-session:") && isPlannedCookSession(batch.id.slice("cook-session:".length), sourceDate, sourceSlot)
    ) : [],
  };
}
