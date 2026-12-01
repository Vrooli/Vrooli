import { ArrowDown, ArrowUp, ListOrdered, Plus } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import type { ManualShoppingInput, ShoppingLine } from "../../api/planning";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { aisleLabel, otherAisle } from "./shoppingLine";

const copy = strings.manualGroceries;

export function AisleSelect({ order, value, disabled, onChange, label }: {
  order: string[];
  value: string;
  disabled?: boolean;
  onChange: (aisle: string) => void;
  label?: string;
}) {
  const { t } = useTranslation();
  return <label className="groceries-aisle-select">{label ?? t(copy.aisle)}
    <select value={value} disabled={disabled} onChange={(event) => onChange(event.target.value)}>
      {order.map((aisle) => <option key={aisle} value={aisle}>{t(aisleLabel(aisle))}</option>)}
    </select>
  </label>;
}

export function ManualGroceries({ aisles, disabled, onAdd, onOrder }: {
  aisles: string[];
  disabled: boolean;
  onAdd: (item: ManualShoppingInput) => Promise<boolean>;
  onOrder: (order: string[]) => Promise<boolean>;
}) {
  const { t } = useTranslation();
  const [panel, setPanel] = useState<"add" | "order">();
  const [name, setName] = useState("");
  const [amount, setAmount] = useState("1");
  const [unit, setUnit] = useState("item");
  const [aisle, setAisle] = useState(otherAisle);
  const [order, setOrder] = useState(aisles);
  const requestKey = useRef<string>();
  const nameInput = useRef<HTMLInputElement>(null);
  const addButton = useRef<HTMLButtonElement>(null);
  const orderButton = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    if (panel === "add") nameInput.current?.focus();
  }, [panel]);

  function close() {
    setPanel(undefined);
    (panel === "add" ? addButton : orderButton).current?.focus();
  }

  function move(index: number, offset: number) {
    const next = [...order];
    const target = index + offset;
    const [aisle] = next.splice(index, 1);
    if (!aisle) return;
    next.splice(target, 0, aisle);
    setOrder(next);
  }

  async function saveItem() {
    requestKey.current ??= `manual:${crypto.randomUUID()}`;
    if (await onAdd({ lineKey: requestKey.current, label: name.trim(), amount: amount.trim(), unit: unit.trim(), aisle })) {
      requestKey.current = undefined;
      setName(""); setAmount("1"); setUnit("item"); setAisle(otherAisle);
      close();
    }
  }

  async function saveOrder() {
    if (await onOrder(order)) close();
  }

  return <div className="groceries-manual-tools">
    <div className="groceries-manual-buttons">
      <button ref={addButton} className="groceries-quiet-button" type="button" aria-expanded={panel === "add"} onClick={() => panel === "add" ? close() : setPanel("add")}>
        <Plus size={17} aria-hidden="true" />{t(copy.add)}
      </button>
      <button ref={orderButton} className="groceries-quiet-button" type="button" aria-expanded={panel === "order"} onClick={() => {
        if (panel === "order") close();
        else { setOrder(aisles); setPanel("order"); }
      }}>
        <ListOrdered size={17} aria-hidden="true" />{t(copy.order)}
      </button>
    </div>
    {panel === "add" && <form className="groceries-manual-panel" onSubmit={(event) => { event.preventDefault(); void saveItem(); }}>
      <div className="groceries-manual-fields">
        <label>{t(copy.name)}<input ref={nameInput} required maxLength={120} value={name} onChange={(event) => { requestKey.current = undefined; setName(event.target.value); }} /></label>
        <label>{t(copy.quantity)}<input required inputMode="decimal" maxLength={24} value={amount} onChange={(event) => { requestKey.current = undefined; setAmount(event.target.value); }} /></label>
        <label>{t(copy.unit)}<input required maxLength={24} value={unit} onChange={(event) => { requestKey.current = undefined; setUnit(event.target.value); }} /></label>
        <AisleSelect order={aisles} value={aisle} onChange={(value) => { requestKey.current = undefined; setAisle(value); }} />
      </div>
      <div className="groceries-manual-buttons">
        <button type="submit" className="groceries-primary-button" disabled={disabled || !name.trim() || !unit.trim()}>{t(copy.save)}</button>
        <button type="button" className="groceries-text-button" onClick={close}>{t(copy.cancel)}</button>
      </div>
    </form>}
    {panel === "order" && <form className="groceries-manual-panel" onSubmit={(event) => { event.preventDefault(); void saveOrder(); }}>
      <p>{t(copy.orderHelp)}</p>
      <ol className="groceries-aisle-order">
        {order.map((aisle, index) => <li key={aisle}>
          <span>{t(aisleLabel(aisle))}</span>
          <button type="button" aria-label={t(copy.moveUp, { aisle: t(aisleLabel(aisle)) })} disabled={index === 0} onClick={() => move(index, -1)}><ArrowUp size={17} aria-hidden="true" /></button>
          <button type="button" aria-label={t(copy.moveDown, { aisle: t(aisleLabel(aisle)) })} disabled={index === order.length - 1} onClick={() => move(index, 1)}><ArrowDown size={17} aria-hidden="true" /></button>
        </li>)}
      </ol>
      <div className="groceries-manual-buttons">
        <button type="submit" className="groceries-primary-button" disabled={disabled || order.every((aisle, index) => aisle === aisles[index])}>{t(copy.saveOrder)}</button>
        <button type="button" className="groceries-text-button" onClick={close}>{t(copy.cancel)}</button>
      </div>
    </form>}
  </div>;
}

export function ManualHistory({ lines, disabled, onRestore }: {
  lines: ShoppingLine[];
  disabled: boolean;
  onRestore: (line: ShoppingLine) => void;
}) {
  const { t } = useTranslation();
  if (!lines.length) return null;
  return <details className="groceries-manual-history">
    <summary>{t(copy.history)}</summary>
    <ul>{lines.map((line) => <li key={line.key}>
      <div>
        <strong>{line.label}</strong>
        {line.manualFulfilled && <p>{t(copy.fulfilled, { quantity: line.manualFulfilled })}</p>}
        {line.manualRemoved && <p>{t(copy.removed)}</p>}
      </div>
      {line.manualRemoved && <button type="button" className="groceries-quiet-button" disabled={disabled} onClick={() => onRestore(line)}>{t(copy.restore, { item: line.label })}</button>}
    </li>)}</ul>
  </details>;
}
