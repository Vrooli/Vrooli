import { useEffect, useRef, useState } from "react";
import { listCatalogRevisions, type CatalogRevision } from "../../api/catalog";
import {
  createSupplementSchedule,
  listSupplementSchedules,
  updateSupplementSchedule,
  type SupplementSchedule,
} from "../../api/supplement";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { formatDate, formatList } from "../../i18n/format";
import { catalogRevisionReference } from "../../lib/supplementNutrition";
import { SupplementIntakes } from "./SupplementIntakes";

const copy = strings.nutritionPage;
const days = [1, 2, 3, 4, 5, 6, 0];
const manualProduct = "manual";
const field = "min-h-11 min-w-0 rounded border bg-app-surface px-3";
const secondaryAction = "min-h-11 rounded border px-3 disabled:opacity-50";
const primaryAction = "min-h-11 rounded bg-app-primary px-4 font-medium text-app-primary-foreground disabled:opacity-50";

function dayName(day: number, weekday: "long" | "short" = "long") {
  return formatDate(Date.UTC(2024, 0, 7 + day), { weekday, timeZone: "UTC" });
}

type ScheduleDraft = {
  productRevisionId: string;
  dose: string;
  doseUnit: string;
  weekdays: number[];
  localTimes: string[];
  startDate: string;
  endDate: string;
};

function newDraft(today: string): ScheduleDraft {
  return { productRevisionId: "", dose: "", doseUnit: "serving", weekdays: [], startDate: today, endDate: "", localTimes: [] };
}

export function SupplementSchedules({
  workspaceId,
  today,
  onChange,
  onRecord,
}: {
  workspaceId: string;
  today: string;
  onChange: () => void;
  onRecord: () => void;
}) {
  const { t } = useTranslation();
  const [schedules, setSchedules] = useState<SupplementSchedule[]>([]);
  const [catalog, setCatalog] = useState<CatalogRevision[]>([]);
  const [state, setState] = useState<"loading" | "ready" | "error">("loading");
  const [editing, setEditing] = useState<SupplementSchedule>();
  const [draft, setDraft] = useState(() => newDraft(today));
  const [daily, setDaily] = useState(true);
  const [product, setProduct] = useState("");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const productField = useRef<HTMLSelectElement>(null);

  useEffect(() => {
    let active = true;
    void Promise.all([listSupplementSchedules(workspaceId), listCatalogRevisions(workspaceId)])
      .then(([loadedSchedules, products]) => {
        if (!active) return;
        setSchedules(loadedSchedules);
        setCatalog(products.filter((revision) => revision.productName.trim() !== ""));
        setState("ready");
      })
      .catch(() => { if (active) setState("error"); });
    return () => { active = false; };
  }, [workspaceId]);

  useEffect(() => {
    if (editing) productField.current?.focus();
  }, [editing]);

  const productLabels = new Map(catalog.map((item) => {
    const title = t(copy.revisionOption, { name: item.productName, revision: String(item.revision) });
    const source = item.sourceRef || item.name;
    return [catalogRevisionReference(item), source === item.productName ? title : `${title} · ${source}`];
  }));
  const products = new Map(catalog.map((item) => [catalogRevisionReference(item), item]));
  const labelBasis = products.get(product);
  const resolvedProduct = product === manualProduct ? draft.productRevisionId.trim() : product;
  const weekdays = daily ? [0, 1, 2, 3, 4, 5, 6] : [...draft.weekdays].sort();
  const valid = resolvedProduct !== "" && draft.dose.trim() !== "" && draft.doseUnit.trim() !== "" &&
    draft.startDate !== "" && (!draft.endDate || draft.endDate >= draft.startDate) && weekdays.length > 0 &&
    draft.localTimes.every(Boolean) && new Set(draft.localTimes).size === draft.localTimes.length;

  function clearForm() {
    setEditing(undefined);
    setDraft(newDraft(today));
    setDaily(true);
    setProduct("");
  }

  function edit(schedule: SupplementSchedule) {
    setError("");
    setEditing(schedule);
    setDraft(schedule);
    setDaily(schedule.weekdays.length === days.length);
    setProduct(productLabels.has(schedule.productRevisionId) ? schedule.productRevisionId : manualProduct);
  }

  async function save() {
    if (!valid || saving) return;
    setSaving(true);
    setError("");
    const input = {
      workspaceId, productRevisionId: resolvedProduct, dose: draft.dose.trim(), doseUnit: draft.doseUnit.trim(),
      weekdays, startDate: draft.startDate, endDate: draft.endDate, confirmed: true, localTimes: draft.localTimes,
    };
    try {
      if (editing) {
        const updated = await updateSupplementSchedule({
          ...input, id: editing.id, expectedRevision: editing.revision, paused: editing.paused,
        });
        setSchedules((items) => items.map((item) => item.id === updated.id ? updated : item));
      } else {
        const created = await createSupplementSchedule(input);
        setSchedules((items) => [created, ...items]);
      }
      clearForm();
      onChange();
    } catch (err) {
      setError(err instanceof Error ? err.message : t(copy.scheduleFailed));
    } finally {
      setSaving(false);
    }
  }

  async function toggle(schedule: SupplementSchedule) {
    setSaving(true);
    setError("");
    try {
      const updated = await updateSupplementSchedule({
        workspaceId, id: schedule.id, expectedRevision: schedule.revision, dose: schedule.dose, doseUnit: schedule.doseUnit,
        weekdays: schedule.weekdays, startDate: schedule.startDate, endDate: schedule.endDate,
        paused: !schedule.paused, confirmed: schedule.confirmed,
      });
      setSchedules((items) => items.map((item) => item.id === updated.id ? updated : item));
      onChange();
    } catch (err) {
      setError(err instanceof Error ? err.message : t(copy.scheduleUpdateFailed));
    } finally {
      setSaving(false);
    }
  }

  function changeTime(index: number, value?: string) {
    setDraft((current) => ({
      ...current,
      localTimes: value === undefined
        ? current.localTimes.filter((_, position) => position !== index)
        : current.localTimes.map((time, position) => position === index ? value : time),
    }));
  }

  return (
    <section aria-labelledby="nutrition-supplements" className="rounded-lg border bg-app-surface p-5">
      <h2 id="nutrition-supplements" className="font-semibold" tabIndex={-1}>{t(copy.supplementSchedule)}</h2>
      <p className="mt-2 text-sm text-app-muted-foreground">{t(copy.scheduleDescription)}</p>
      {state === "loading" && <p role="status" className="mt-4">{t(copy.loadingSchedules)}</p>}
      {state === "error" && <p role="alert" className="mt-4">{t(copy.loadSchedulesFailed)}</p>}
      {state === "ready" && <div className="mt-4 grid min-w-0 gap-6 xl:grid-cols-2">
        <div className="min-w-0">
          <form className="grid gap-4" onSubmit={(event) => { event.preventDefault(); void save(); }}>
            <fieldset disabled={saving} className="grid min-w-0 gap-4">
              <legend className="mb-3 text-sm font-semibold">{t(editing ? copy.editSchedule : copy.newSchedule)}</legend>
              <label className="grid min-w-0 max-w-md gap-1 text-sm font-medium">
                {t(copy.productRevision)}
                <select ref={productField} className={field} value={product} onChange={(event) => {
                  setProduct(event.target.value);
                  const unit = products.get(event.target.value)?.servingUnit;
                  if (!editing && unit) setDraft((current) => ({ ...current, doseUnit: unit }));
                }}>
                  <option value="">{t(copy.chooseProduct)}</option>
                  {[...productLabels].map(([ref, label]) => <option key={ref} value={ref}>{label}</option>)}
                  <option value={manualProduct}>{t(copy.unlinkedProduct)}</option>
                </select>
                {labelBasis?.servingUnit && labelBasis.servingQuantity && labelBasis.servingQuantity !== "unknown" &&
                  <span className="font-normal text-app-muted-foreground">{t(copy.productBasis, { amount: labelBasis.servingQuantity, unit: labelBasis.servingUnit })}</span>}
              </label>
              {product === manualProduct && <div className="grid max-w-md gap-1 text-sm">
                <label className="font-medium" htmlFor="supplement-reference">{t(copy.productReference)}</label>
                <input id="supplement-reference" aria-describedby="supplement-reference-help" className={field} value={draft.productRevisionId} onChange={(event) => setDraft({ ...draft, productRevisionId: event.target.value })} />
                <p id="supplement-reference-help" className="text-app-muted-foreground">{t(copy.revisionHelp)}</p>
              </div>}
              <div className="grid max-w-md grid-cols-1 gap-3 sm:grid-cols-2">
                <label className="grid min-w-0 gap-1 text-sm font-medium">
                  {t(copy.dose)}
                  <input className={field} inputMode="decimal" value={draft.dose} onChange={(event) => setDraft({ ...draft, dose: event.target.value })} />
                </label>
                <label className="grid min-w-0 gap-1 text-sm font-medium">
                  {t(copy.doseUnit)}
                  <input className={field} value={draft.doseUnit} onChange={(event) => setDraft({ ...draft, doseUnit: event.target.value })} />
                </label>
                <label className="grid min-w-0 gap-1 text-sm font-medium">
                  {t(copy.startDate)}
                  <input type="date" className={field} value={draft.startDate} onChange={(event) => setDraft({ ...draft, startDate: event.target.value })} />
                </label>
                <label className="grid min-w-0 gap-1 text-sm font-medium">
                  {t(copy.endDate)}
                  <input type="date" className={field} min={draft.startDate} value={draft.endDate} onChange={(event) => setDraft({ ...draft, endDate: event.target.value })} />
                </label>
              </div>
              <fieldset className="min-w-0">
                <legend className="text-sm font-medium">{t(copy.repeatSchedule)}</legend>
                <div className="flex flex-wrap gap-x-4">
                  <label className="flex min-h-11 items-center gap-2 text-sm"><input type="radio" name="schedule-repeat" checked={daily} onChange={() => setDaily(true)} />{t(copy.everyDay)}</label>
                  <label className="flex min-h-11 items-center gap-2 text-sm"><input type="radio" name="schedule-repeat" checked={!daily} onChange={() => setDaily(false)} />{t(copy.selectedDays)}</label>
                </div>
                {!daily && <div className="flex flex-wrap gap-2">
                  {days.map((day) => <label key={day} className="flex min-h-11 items-center gap-2 rounded border px-3 text-sm">
                    <input type="checkbox" checked={draft.weekdays.includes(day)} onChange={(event) => setDraft({
                      ...draft, weekdays: event.target.checked ? [...draft.weekdays, day] : draft.weekdays.filter((value) => value !== day),
                    })} />
                    {dayName(day)}
                  </label>)}
                </div>}
              </fieldset>
              <fieldset className="min-w-0">
                <legend className="text-sm font-medium">{t(copy.scheduleTimes)}</legend>
                {draft.localTimes.length === 0 && <p className="my-2 text-sm text-app-muted-foreground">{t(copy.timeNotSet)}</p>}
                <div className="my-2 grid max-w-md gap-2">
                  {draft.localTimes.map((time, index) => <div className="flex flex-wrap gap-2" key={index}>
                    <input type="time" className={field} aria-label={t(copy.scheduleTime, { number: index + 1 })} value={time} onChange={(event) => changeTime(index, event.target.value)} />
                    <button type="button" className={secondaryAction} aria-label={t(copy.removeScheduleTime, { number: index + 1 })} onClick={() => changeTime(index)}>{t(copy.removeTime)}</button>
                  </div>)}
                </div>
                {new Set(draft.localTimes.filter(Boolean)).size !== draft.localTimes.filter(Boolean).length && <p role="status" className="my-2 text-sm">{t(copy.uniqueTimes)}</p>}
                <button type="button" className={secondaryAction} onClick={() => setDraft({ ...draft, localTimes: [...draft.localTimes, ""] })}>{t(copy.addTime)}</button>
              </fieldset>
            </fieldset>
            <div className="flex flex-wrap gap-3">
              <button type="submit" className={primaryAction} disabled={!valid || saving}>{t(copy.saveSchedule)}</button>
              {editing && <button type="button" className={secondaryAction} disabled={saving} onClick={clearForm}>{t(strings.actions.cancel)}</button>}
            </div>
          </form>
          {error && <p role="alert" className="mt-3 text-sm">{error}</p>}
          {schedules.length > 0 && <ul aria-label={t(copy.schedules)} className="mt-5 divide-y rounded border">
            {schedules.map((schedule) => <li key={schedule.id} className="flex flex-wrap items-center justify-between gap-3 p-3 text-sm">
              <div className="min-w-0 break-words">
                <p className="font-semibold">{productLabels.get(schedule.productRevisionId) ?? schedule.productRevisionId}</p>
                <p>{schedule.dose} {schedule.doseUnit} · {schedule.paused ? t(copy.paused) : t(schedule.confirmed ? copy.active : copy.unconfirmed)}</p>
                <p className="text-app-muted-foreground">
                  {schedule.weekdays.length === days.length ? t(copy.everyDay) : formatList(days.filter((day) => schedule.weekdays.includes(day)).map((day) => dayName(day, "short")))}
                  {" · "}{schedule.startDate}{schedule.endDate && ` – ${schedule.endDate}`}
                  {" · "}{schedule.localTimes.length ? formatList(schedule.localTimes) : t(copy.timeNotSet)}
                </p>
              </div>
              <div className="flex flex-wrap gap-2">
                <button type="button" className={secondaryAction} disabled={saving} onClick={() => edit(schedule)}>{t(copy.editSchedule)}</button>
                {schedule.confirmed && <button type="button" className={secondaryAction} disabled={saving || editing?.id === schedule.id} onClick={() => void toggle(schedule)}>
                  {t(schedule.paused ? copy.resume : copy.pause)}
                </button>}
              </div>
            </li>)}
          </ul>}
        </div>
        <SupplementIntakes workspaceId={workspaceId} today={today} productLabels={productLabels} products={products} schedules={schedules} onChange={onRecord} />
      </div>}
    </section>
  );
}
