import { ArrowDown, ArrowUp, ListOrdered, Plus } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import type { ShoppingLine } from "../../api/planning";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { aisleLabel, formatShoppingQuantity, otherAisle } from "./shoppingLine";
import { manualQuantity, type useManualShoppingOutbox } from "./useManualShoppingOutbox";
import "./manual-outbox.css";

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

export function ManualGroceries({ aisles, online, orderDisabled, outbox, onOrder }: {
  aisles: string[];
  online: boolean;
  orderDisabled: boolean;
  outbox: ReturnType<typeof useManualShoppingOutbox>;
  onOrder: (order: string[]) => Promise<boolean>;
}) {
  const { t } = useTranslation();
  const [panel, setPanel] = useState<"add" | "order">();
  const [name, setName] = useState("");
  const [amount, setAmount] = useState("1");
  const [unit, setUnit] = useState("item");
  const [aisle, setAisle] = useState(otherAisle);
  const [order, setOrder] = useState(aisles);
  const [editing, setEditing] = useState<string>();
  const [invalid, setInvalid] = useState(false);
  const requestKey = useRef<string>();
  const nameInput = useRef<HTMLInputElement>(null);
  const amountInput = useRef<HTMLInputElement>(null);
  const addButton = useRef<HTMLButtonElement>(null);
  const orderButton = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    if (panel === "add") nameInput.current?.focus();
  }, [panel]);

  function close(clearForm = false) {
    if (panel === "add" && (clearForm || editing)) {
      requestKey.current = undefined;
      setName(""); setAmount("1"); setUnit("item"); setAisle(otherAisle); setEditing(undefined); setInvalid(false);
    }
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

  function saveItem() {
    const quantity = manualQuantity(amount);
    if (!quantity) {
      setInvalid(true);
      amountInput.current?.focus();
      return;
    }
    requestKey.current ??= `manual:${crypto.randomUUID()}`;
    if (outbox.add({ lineKey: requestKey.current, label: name.trim(), amount: quantity, unit: unit.trim(), aisle }, editing)) {
      close(true);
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
    {panel === "add" && <form className="groceries-manual-panel" onSubmit={(event) => { event.preventDefault(); saveItem(); }}>
      <div className="groceries-manual-fields">
        <label>{t(copy.name)}<input ref={nameInput} required maxLength={120} value={name} onChange={(event) => { requestKey.current = undefined; setName(event.target.value); }} /></label>
        <label>{t(copy.quantity)}<input ref={amountInput} required inputMode="decimal" maxLength={24} value={amount} aria-invalid={invalid}
          onChange={(event) => { requestKey.current = undefined; setAmount(event.target.value); setInvalid(false); }} /></label>
        <label>{t(copy.unit)}<input required maxLength={24} value={unit} onChange={(event) => { requestKey.current = undefined; setUnit(event.target.value); }} /></label>
        <AisleSelect order={aisles} value={aisle} onChange={(value) => { requestKey.current = undefined; setAisle(value); }} />
      </div>
      {invalid && <p role="alert">{t(copy.invalidQuantity)}</p>}
      <div className="groceries-manual-buttons">
        <button type="submit" className="groceries-primary-button" disabled={!name.trim() || !unit.trim()}>{t(online ? copy.save : copy.saveOnDevice)}</button>
        <button type="button" className="groceries-text-button" onClick={() => close()}>{t(copy.cancel)}</button>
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
        <button type="submit" className="groceries-primary-button" disabled={orderDisabled || order.every((aisle, index) => aisle === aisles[index])}>{t(copy.saveOrder)}</button>
        <button type="button" className="groceries-text-button" onClick={() => close()}>{t(copy.cancel)}</button>
      </div>
    </form>}
    <span className="sr-only" role="status">{!online && outbox.entries.length > 0 &&
      t(outbox.entries.length === 1 ? copy.outboxLocalOne : copy.outboxLocalCount, { count: outbox.entries.length })}</span>
    {outbox.error && <p className="groceries-feedback groceries-feedback-error" role="alert">{t(outbox.error)}</p>}
    {outbox.entries.length > 0 && <section className="groceries-manual-outbox" aria-label={t(copy.outboxHeading)}>
      <header><h3>{t(copy.outboxHeading)}</h3>
        {outbox.syncing && <span role="status">{t(copy.outboxSyncing)}</span>}
        {online && outbox.error && outbox.entries.some(({ status }) => status !== "rejected") &&
          <button className="groceries-quiet-button" type="button" disabled={outbox.syncing} onClick={(event) => {
            const trigger = event.currentTarget;
            void outbox.sync().then(() => requestAnimationFrame(() => {
              if (!trigger.isConnected && document.activeElement === document.body) addButton.current?.focus();
            }));
          }}>{t(copy.outboxRetry)}</button>}
      </header>
      <ul>{outbox.entries.map(({ item, status }) => <li key={item.lineKey}>
        <div><strong>{item.label}</strong><span>{formatShoppingQuantity(t(strings.kitchen.quantityWithUnit, item))} · {t(aisleLabel(item.aisle))}</span></div>
        <div>
          <span>{t(status === "rejected" ? copy.outboxRejected : status === "acknowledged" ? copy.outboxAcknowledged : copy.outboxSaved)}</span>
          {status === "rejected" && panel !== "add" && <button type="button" className="groceries-text-button" onClick={() => {
            requestKey.current = undefined;
            setEditing(item.lineKey); setName(item.label); setAmount(item.amount); setUnit(item.unit); setAisle(item.aisle); setInvalid(false); setPanel("add");
          }}>{t(copy.outboxEdit, { item: item.label })}</button>}
          {(status === "queued" || status === "rejected") && editing !== item.lineKey && <button type="button" className="groceries-text-button" onClick={() => {
            outbox.discard(item.lineKey);
            addButton.current?.focus();
          }}>{t(copy.outboxDiscard, { item: item.label })}</button>}
        </div>
      </li>)}</ul>
    </section>}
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
        {line.manualFulfilled && <p>{t(copy.fulfilled, { quantity: formatShoppingQuantity(line.manualFulfilled) })}</p>}
        {line.manualRemoved && <p>{t(copy.removed)}</p>}
      </div>
      {line.manualRemoved && <button type="button" className="groceries-quiet-button" disabled={disabled} onClick={() => onRestore(line)}>{t(copy.restore, { item: line.label })}</button>}
    </li>)}</ul>
  </details>;
}
