import { useId, useRef, useState } from "react";
import type { ShoppingLine } from "../../api/planning";
import { strings } from "../../consts/strings";
import { selectors } from "../../consts/selectors";
import { useTranslation } from "../../i18n";
import { normalizeQuantity } from "../offline/actualDrafts";

export function PickupEditor({ workspaceId, line, online, busy, locked, onSave }: {
  workspaceId: string;
  line: ShoppingLine;
  online: boolean;
  busy: boolean;
  locked: boolean;
  onSave: (amount: string, unit: string) => Promise<boolean>;
}) {
  const { t } = useTranslation();
  const copy = strings.pickup;
  const key = `nooch.pickup-edit.v1:${workspaceId}:${line.key}`;
  const id = useId();
  const button = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false);
  const [amount, setAmount] = useState("");
  const [unit, setUnit] = useState("");
  const parsed = normalizeQuantity(amount.trim());
  const unitText = unit.trim();
  if (line.pickupUnit === undefined && !line.pickup) return null;

  function showEditor() {
    let value: { amount: string; unit: string } = { amount: line.pickup?.amount ?? "", unit: line.pickup?.unit ?? line.pickupUnit ?? "" };
    try {
      const raw = sessionStorage.getItem(key);
      if (raw && raw.length <= 1024) {
        const draft: unknown = JSON.parse(raw);
        if (draft && typeof draft === "object" && "amount" in draft && typeof draft.amount === "string" &&
          "unit" in draft && typeof draft.unit === "string") value = { amount: draft.amount, unit: draft.unit };
      }
    } catch { /* The current editor still works without session storage. */ }
    setAmount(value.amount);
    setUnit(value.unit);
    setOpen(true);
  }

  function edit(nextAmount: string, nextUnit: string) {
    setAmount(nextAmount);
    setUnit(nextUnit);
    try { sessionStorage.setItem(key, JSON.stringify({ amount: nextAmount, unit: nextUnit })); }
    catch { /* Keep the measurements in the current editor. */ }
  }

  async function save() {
    if (!parsed || parsed === "0" || !unitText || locked || busy) return;
    const active = document.activeElement;
    if (!await onSave(parsed, unitText)) return;
    try { sessionStorage.removeItem(key); } catch { /* The saved pickup is available from the API. */ }
    setOpen(false);
    if (document.activeElement === active || document.activeElement === document.body) button.current?.focus();
  }

  return <div className="groceries-pickup-editor">
    <button data-testid={selectors.groceriesActions.pickupAmountFor({ key: line.key })} type="button" className="groceries-pickup-quantity" ref={button} disabled={locked}
      data-groceries-focus="quantity" data-line-key={line.key} aria-expanded={open} aria-controls={id}
      aria-label={t(copy.editLabel, { item: line.label })} onClick={() => { if (open) setOpen(false); else showEditor(); }}>
      {t(line.pickup ? copy.changeAmount : copy.pickupAmount)}
    </button>
    <form id={id} hidden={!open} className="groceries-pickup-fields" onSubmit={(event) => { event.preventDefault(); void save(); }}>
      <div className="groceries-pickup-inputs">
        <label>{t(copy.amount)}<input data-testid={selectors.groceriesActions.pickupQuantityFor({ key: line.key })} aria-label={t(copy.amountLabel, { item: line.label })} inputMode="decimal" maxLength={64}
          aria-invalid={Boolean(amount && (!parsed || parsed === "0"))} disabled={busy || locked} value={amount}
          onChange={(event) => edit(event.target.value, unit)} /></label>
        <label>{t(copy.unit)}<input aria-label={t(copy.unitLabel, { item: line.label })} maxLength={24}
          disabled={busy || locked} value={unit} onChange={(event) => edit(amount, event.target.value)} /></label>
      </div>
      {!online && <p>{t(copy.offline)}</p>}
        <button data-testid={selectors.groceriesActions.savePickupFor({ key: line.key })} type="submit" className="groceries-quiet-button" disabled={!parsed || parsed === "0" || !unitText || busy || locked}>
        {t(busy ? copy.saving : copy.save)}
      </button>
    </form>
  </div>;
}
