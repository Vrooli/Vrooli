import { useEffect, useRef, useState } from "react";
import { useLocation } from "react-router-dom";
import type { CatalogRevision } from "../../api/catalog";
import {
  listSupplementIntakes,
  recordSupplementIntake,
  scheduleAppliesOnLocalDate,
  type SupplementIntake,
  type SupplementSchedule,
} from "../../api/supplement";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";

const copy = strings.nutritionPage.supplementIntake;
const field = "min-h-11 min-w-0 rounded border bg-app-surface px-3";
const secondary = "min-h-11 rounded border px-3 disabled:opacity-50";

export function SupplementIntakes({ workspaceId, today, productLabels, products, schedules, onChange }: {
  workspaceId: string;
  today: string;
  productLabels: Map<string, string>;
  products: Map<string, CatalogRevision>;
  schedules: SupplementSchedule[];
  onChange: () => void;
}) {
  const { t } = useTranslation();
  const { hash } = useLocation();
  const [items, setItems] = useState<SupplementIntake[]>();
  const [date, setDate] = useState(today);
  const [product, setProduct] = useState("");
  const [scheduled, setScheduled] = useState("");
  const [quantity, setQuantity] = useState("");
  const [unit, setUnit] = useState("");
  const [correction, setCorrection] = useState<SupplementIntake>();
  const [saving, setSaving] = useState(false);
  const [status, setStatus] = useState("");
  const [error, setError] = useState("");
  const quantityField = useRef<HTMLInputElement>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const operation = useRef<{ id: string; signature: string }>();

  useEffect(() => {
    let active = true;
    void listSupplementIntakes(workspaceId).then((loaded) => {
      if (active) setItems(loaded);
    }).catch(() => {
      if (active) setError(t(copy.loadFailed));
    });
    return () => { active = false; };
  }, [t, workspaceId]);

  useEffect(() => {
    if (correction) quantityField.current?.focus();
  }, [correction]);
  useEffect(() => {
    if (hash === "#nutrition-supplement-intake") heading.current?.focus();
  }, [hash]);

  const replaced = new Set(items?.map((item) => item.correctionOf));
  const choices = schedules
    .filter((schedule) => productLabels.has(schedule.productRevisionId) && scheduleAppliesOnLocalDate(schedule, date))
    .flatMap((schedule) => (schedule.localTimes.length ? schedule.localTimes : [""]).map((time) => ({
      key: `${schedule.id}:${schedule.revision}:${time}`, schedule, time,
    })))
    .filter(({ schedule, time }) => !items?.some((item) => item.date === date && item.scheduleId === schedule.id && item.scheduledLocalTime === time));
  const selected = choices.find(({ key }) => key === scheduled);
  const productRevisionId = correction?.productRevisionId ?? selected?.schedule.productRevisionId ?? product;
  const entryDate = correction?.date ?? date;
  const amountValid = /^(?:0|[1-9]\d*)(?:\.\d+)?$/.test(quantity.trim()) && /[1-9]/.test(quantity);
  const valid = Boolean(items && entryDate && entryDate <= today && productRevisionId && amountValid && unit.trim()
    && (correction || !scheduled || selected));

  function clearEntry() {
    setProduct("");
    setScheduled("");
    setQuantity("");
    setUnit("");
    setCorrection(undefined);
    operation.current = undefined;
  }

  async function save() {
    if (!valid || saving) return;
    const input = {
      workspaceId, date: entryDate, productRevisionId, quantity: quantity.trim(), unit: unit.trim(),
      scheduleId: correction?.scheduleId ?? selected?.schedule.id ?? "",
      scheduleRevision: correction?.scheduleRevision ?? selected?.schedule.revision ?? 0n,
      scheduledLocalTime: correction?.scheduledLocalTime ?? selected?.time ?? "",
      correctionOf: correction?.id ?? "",
    };
    const signature = JSON.stringify({ ...input, scheduleRevision: String(input.scheduleRevision) });
    if (operation.current?.signature !== signature) operation.current = { id: crypto.randomUUID(), signature };
    setSaving(true);
    setStatus("");
    setError("");
    try {
      const receipt = await recordSupplementIntake({ ...input, id: operation.current.id });
      setItems((current) => [...(current ?? []).filter((item) => item.id !== receipt.id), receipt]);
      clearEntry();
      setStatus(t(copy.saved));
      onChange();
    } catch (err) {
      setError(err instanceof Error ? err.message : t(copy.saveFailed));
    } finally {
      setSaving(false);
    }
  }

  function correct(item: SupplementIntake) {
    setCorrection(item);
    setQuantity(item.quantity);
    setUnit(item.unit);
    setStatus("");
    setError("");
  }

  return (
    <section aria-labelledby="nutrition-supplement-intake" className="min-w-0 border-t pt-5 xl:border-s xl:border-t-0 xl:ps-6 xl:pt-0">
      <h3 id="nutrition-supplement-intake" ref={heading} tabIndex={-1} className="font-semibold">{t(copy.heading)}</h3>
      {error && <p role="alert" className="mt-2 text-sm text-app-danger">{error}</p>}
      {status && <p role="status" className="mt-2 text-sm">{status}</p>}
      {!productLabels.size && <p className="mt-2 text-sm text-app-muted-foreground">{t(copy.noProducts)}</p>}
      {(productLabels.size > 0 || correction) && <form className="mt-3 grid gap-3" onSubmit={(event) => { event.preventDefault(); void save(); }}>
        <fieldset disabled={saving || !items} className="grid min-w-0 max-w-md gap-3">
          <legend className="sr-only">{t(copy.heading)}</legend>
          {correction ? <p className="text-sm">{t(copy.correcting, {
            product: productLabels.get(correction.productRevisionId) ?? correction.productRevisionId, date: correction.date,
          })}</p> : <>
            <label className="grid gap-1 text-sm font-medium">{t(copy.date)}
              <input type="date" className={field} max={today} value={date} onChange={(event) => { setDate(event.target.value); setScheduled(""); }} />
            </label>
            {choices.length > 0 && <label className="grid min-w-0 gap-1 text-sm font-medium">{t(copy.occurrence)}
              <select className={field} value={scheduled} onChange={(event) => {
                const key = event.target.value;
                setScheduled(key);
                const choice = choices.find((item) => item.key === key);
                setUnit(choice?.schedule.doseUnit ?? products.get(product)?.servingUnit ?? "");
              }}>
                <option value="">{t(copy.unscheduled)}</option>
                {choices.map(({ key, schedule, time }) => <option key={key} value={key}>
                  {productLabels.get(schedule.productRevisionId)}{time && ` · ${time}`} · {schedule.dose} {schedule.doseUnit}
                </option>)}
              </select>
            </label>}
            {!selected && <div className="grid min-w-0 gap-1 text-sm font-medium">
              <label htmlFor="recorded-supplement-product">{t(copy.product)}</label>
              <select id="recorded-supplement-product" className={field} value={product} onChange={(event) => {
                setProduct(event.target.value);
                setScheduled("");
                setUnit(products.get(event.target.value)?.servingUnit ?? "");
              }}>
                <option value="">{t(strings.nutritionPage.chooseProduct)}</option>
                {[...productLabels].map(([pin, label]) => <option key={pin} value={pin}>{label}</option>)}
              </select>
            </div>}
          </>}
          <div className="grid gap-3 sm:grid-cols-2">
            <label className="grid gap-1 text-sm font-medium">{t(copy.quantity)}
              <input ref={quantityField} className={field} inputMode="decimal" value={quantity} onChange={(event) => setQuantity(event.target.value)} />
            </label>
            <label className="grid gap-1 text-sm font-medium">{t(copy.unit)}
              <input className={field} value={unit} onChange={(event) => setUnit(event.target.value)} />
            </label>
          </div>
        </fieldset>
        <div className="flex flex-wrap gap-2">
          <button type="submit" className="min-h-11 rounded bg-app-primary px-4 font-medium text-app-primary-foreground disabled:opacity-50" disabled={!valid || saving}>
            {t(correction ? copy.saveCorrection : copy.record)}
          </button>
          {correction && <button type="button" onClick={clearEntry} className={secondary} disabled={saving}>{t(strings.actions.cancel)}</button>}
        </div>
      </form>}
      {Boolean(items?.length) && <ul aria-label={t(copy.history)} className="mt-4 divide-y rounded border">
        {[...(items ?? [])].reverse().map((item) => <li key={item.id} className="flex flex-wrap items-center justify-between gap-3 p-3 text-sm">
          <div className="min-w-0 break-words">
            <p className="font-medium">{productLabels.get(item.productRevisionId) ?? item.productRevisionId}</p>
            <p>{item.date} · {item.quantity} {item.unit}{item.scheduledLocalTime && ` · ${item.scheduledLocalTime}`}</p>
            {replaced.has(item.id) ? <p className="text-app-muted-foreground">{t(copy.corrected)}</p> :
              item.correctionOf && <p className="text-app-muted-foreground">{t(copy.correction)}</p>}
          </div>
          {!replaced.has(item.id) && <button type="button" className={secondary} disabled={saving} onClick={() => correct(item)}>{t(copy.correct)}</button>}
        </li>)}
      </ul>}
    </section>
  );
}
