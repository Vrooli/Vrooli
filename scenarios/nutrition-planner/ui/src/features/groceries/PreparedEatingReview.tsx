import { Code, ConnectError } from "@connectrpc/connect";
import { OverlayActionBar } from "@vrooli/react-component-library/OverlayActionBar/1";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";
import { useEffect, useId, useRef, useState } from "react";
import { recordPreparedIntake, undoPreparedIntake, type PreparedIntakeReceipt } from "../../api/nutrition";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { formatDate, formatNumber } from "../../i18n/format";
import { PreparationCostText } from "../cost/PreparationCostText";
import { connectionFailed, normalizeQuantity, useOnline } from "../offline/actualDrafts";
import { formatShortDate, mealSlotLabel } from "../week/weekCopy";

const copy = strings.preparedEating;
type BatchChoice = { id: string; maximum: string; position: number };
type RecordTarget = { kind: "record"; batch: BatchChoice };
type UndoTarget = { kind: "undo"; receipt: PreparedIntakeReceipt; number: string };
type Target = RecordTarget | UndoTarget;

type Pending = { kind: "record"; operationId: string; batchId: string; recipeId: string; recipeRevision: string; planRevision: string; quantity: string }
  | { kind: "undo"; operationId: string; intakeId: string };

function readPending(key: string): Pending | undefined {
  try {
    const raw = localStorage.getItem(key);
    if (!raw || raw.length > 4096) return;
    const value: unknown = JSON.parse(raw);
    if (!value || typeof value !== "object" || !("operationId" in value) || typeof value.operationId !== "string") return;
    if ("kind" in value && value.kind === "undo" && "intakeId" in value && typeof value.intakeId === "string") {
      return { kind: value.kind, operationId: value.operationId, intakeId: value.intakeId };
    }
    if ("kind" in value && value.kind === "record" && "batchId" in value && typeof value.batchId === "string"
      && "recipeId" in value && typeof value.recipeId === "string"
      && "recipeRevision" in value && typeof value.recipeRevision === "string" && /^\d+$/.test(value.recipeRevision)
      && "planRevision" in value && typeof value.planRevision === "string" && /^\d+$/.test(value.planRevision)
      && "quantity" in value && typeof value.quantity === "string" && normalizeQuantity(value.quantity)) {
      return { kind: value.kind, operationId: value.operationId, batchId: value.batchId, recipeId: value.recipeId,
        recipeRevision: value.recipeRevision, planRevision: value.planRevision, quantity: value.quantity };
    }
  } catch { /* A disabled or invalid browser store has no recoverable operation. */ }
}

function storePending(key: string, entry?: Pending) {
  try {
    if (entry) localStorage.setItem(key, JSON.stringify(entry));
    else localStorage.removeItem(key);
  } catch { /* Keep the operation in memory if the browser store is unavailable. */ }
}

type Props = {
  workspaceId: string;
  date: string;
  slotName: string;
  recipeId: string;
  recipeName: string;
  recipeRevision: number;
  planRevision: bigint;
  choices: BatchChoice[];
  receipts: PreparedIntakeReceipt[];
  disabled: boolean;
  onRefresh: () => Promise<void>;
  onBusy: (busy: boolean) => void;
};

export function PreparedEatingReview({
  workspaceId, date, slotName, recipeId, recipeName, recipeRevision, planRevision, choices, receipts, disabled, onRefresh, onBusy,
}: Props) {
  const { t } = useTranslation();
  const online = useOnline();
  const heading = useId();
  const amountId = useId();
  const formId = useId();
  const formRef = useRef<HTMLFormElement>(null);
  const headingRef = useRef<HTMLHeadingElement>(null);
  const dialogTitle = useRef<HTMLSpanElement>(null);
  const trigger = useRef<HTMLElement | null>(null);
  const submitting = useRef(false);
  const key = "nooch.prepared-intake.v1:" + JSON.stringify([workspaceId, date, slotName]);
  const [pending, setPending] = useState(() => readPending(key));
  const [target, setTarget] = useState<Target>();
  const [amount, setAmount] = useState("");
  const [busy, setBusy] = useState(false);
  const [issue, setIssue] = useState<typeof copy.writeFailed | typeof copy.refreshFailed>();
  const [notice, setNotice] = useState<typeof copy.recorded | typeof copy.restored>();
  const original = receipts.filter((receipt) => !receipt.correctionOf);
  const corrections = new Map(receipts.filter((receipt) => receipt.correctionOf).map((receipt) => [receipt.correctionOf, receipt]));
  const totalEaten = original.reduce((total, entry) => corrections.has(entry.id) ? total : total + Number(entry.quantity), 0);
  const quantity = normalizeQuantity(amount.trim());
  const validAmount = target?.kind === "record" && Boolean(quantity) && Number(quantity) > 0 && Number(quantity) <= Number(target.batch.maximum);
  const outcomeRef = useRef<typeof notice>();

  useEffect(() => {
    if (notice && !busy && outcomeRef.current !== notice) {
      outcomeRef.current = notice;
      headingRef.current?.focus();
    }
    if (!notice) outcomeRef.current = undefined;
  }, [busy, notice]);

  function choose(next: Target, element: HTMLElement) {
    trigger.current = element;
    setIssue(undefined);
    setNotice(undefined);
    setAmount(next.kind === "record" && Number(next.batch.maximum) < 1 ? next.batch.maximum : "1");
    setTarget(next);
  }

  async function submit(entry: Pending) {
    if (submitting.current || !online) return;
    submitting.current = true;
    setBusy(true);
    onBusy(true);
    setIssue(undefined);
    storePending(key, entry);
    setPending(entry);
    try {
      if (entry.kind === "record") {
        await recordPreparedIntake({
          workspaceId, date, slotName, operationId: entry.operationId, batchId: entry.batchId, recipeId: entry.recipeId,
          recipeRevision: BigInt(entry.recipeRevision), expectedPlanRevision: BigInt(entry.planRevision), quantity: entry.quantity,
        });
      } else {
        await undoPreparedIntake({ workspaceId, operationId: entry.operationId, intakeId: entry.intakeId });
      }
    } catch (error) {
      const ambiguous = connectionFailed(error) || error instanceof ConnectError &&
        [Code.Unknown, Code.Internal, Code.DeadlineExceeded].includes(error.code);
      if (!ambiguous) {
        storePending(key);
        setPending(undefined);
        setIssue(copy.writeFailed);
        setTarget(undefined);
        await onRefresh().catch(() => setIssue(copy.refreshFailed));
      }
      submitting.current = false;
      setBusy(false);
      onBusy(false);
      return;
    }
    storePending(key);
    setPending(undefined);
    setTarget(undefined);
    setNotice(entry.kind === "record" ? copy.recorded : copy.restored);
    try {
      await onRefresh();
    } catch {
      setIssue(copy.refreshFailed);
    } finally {
      submitting.current = false;
      setBusy(false);
      onBusy(false);
    }
  }

  function submitReview() {
    if (!target || pending) return;
    const operationId = crypto.randomUUID();
    if (target.kind === "undo") {
      void submit({ kind: "undo", operationId, intakeId: target.receipt.id });
    } else if (validAmount) {
      void submit({
          kind: "record", operationId, batchId: target.batch.id, recipeId,
        recipeRevision: String(recipeRevision), planRevision: String(planRevision), quantity,
      });
    }
  }

  function shownAmount(value: string) {
    return t(Number(value) === 1 ? strings.week.portionOne : strings.week.portionOther, {
      amount: formatNumber(Number(value), { maximumFractionDigits: 12 }),
    });
  }

  const locked = disabled || busy || Boolean(pending) || !online || issue === copy.refreshFailed;
  const dialogLabel = t(target?.kind === "undo" ? copy.undoTitle : copy.record);
  if (choices.length === 0 && original.length === 0 && !pending && !notice && !issue) return null;

  return <section className="prepared-eating" aria-labelledby={heading}>
    <h2 id={heading} ref={headingRef} tabIndex={-1}>{t(copy.heading)}</h2>
    {original.length > 0 && <p className="prepared-eating-total"><strong>{t(copy.total, { amount: shownAmount(String(totalEaten)) })}</strong></p>}
    {notice && <p role="status">{t(notice)}</p>}
    {issue && <p role="alert">{t(issue)}</p>}
    {issue === copy.refreshFailed && <button type="button" className="week-quiet-button" disabled={!online}
      onClick={() => void onRefresh().then(() => setIssue(undefined)).catch(() => undefined)}>{t(strings.week.reviewLatest)}</button>}
    {pending && <div className="prepared-eating-pending">
      <p role="status">{t(copy.pending)}</p>
      <button type="button" className="week-quiet-button" disabled={busy || !online} onClick={() => void submit(pending)}>{t(copy.retry)}</button>
    </div>}
    {original.length > 0 && <ol className="prepared-eating-history">
      {original.map((receipt, index) => {
        const reversed = corrections.get(receipt.id);
        const number = formatNumber(index + 1);
        const time = formatDate(new Date(receipt.recordedAt), { hour: "numeric", minute: "2-digit" });
        return <li key={receipt.id}>
          <div>
            <strong>{t(copy.entry, { number, amount: shownAmount(receipt.quantity) })}</strong>
            <p>{t(copy.recordedAt, { time })}{reversed && <> · {t(copy.reversedAt, {
              amount: shownAmount(receipt.quantity), time: formatDate(new Date(reversed.recordedAt), { hour: "numeric", minute: "2-digit" }),
            })}</>}</p>
            {!reversed && <p>{t(strings.preparationCost.eaten)} · <PreparationCostText cost={receipt.preparationCost} /></p>}
          </div>
          {!reversed && <button type="button" className="week-quiet-button" disabled={locked}
            aria-label={t(copy.undoEntry, { number })} onClick={(event) => choose({ kind: "undo", receipt, number }, event.currentTarget)}>{t(copy.undo)}</button>}
        </li>;
      })}
    </ol>}
    {choices.length > 0 && <ul className="prepared-eating-choices">
      {choices.map((batch) => <li key={batch.id}>
        {choices.length > 1 && <span>{t(copy.batchPosition, { number: formatNumber(batch.position), amount: shownAmount(batch.maximum) })}</span>}
        <button type="button" className={corrections.size > 0 ? "week-quiet-button" : "week-primary-button"} disabled={locked}
          aria-label={choices.length > 1 ? t(copy.recordBatch, { number: formatNumber(batch.position) }) : undefined}
          onClick={(event) => choose({ kind: "record", batch }, event.currentTarget)}>{t(copy.record)}</button>
      </li>)}
    </ul>}
    <ResponsiveDialog
      open={Boolean(target) && (!pending || busy)}
      title={<span ref={dialogTitle} tabIndex={-1}>{dialogLabel}</span>}
      ariaLabel={dialogLabel}
      closeLabel={t(strings.actions.cancel)}
      returnFocusRef={trigger}
      initialFocusRef={dialogTitle}
      avoidKeyboard
      onClose={() => { if (!busy) setTarget(undefined); }}
      size="sm"
      contentPadding="comfortable"
      panelClassName="prepared-eating-dialog"
      footer={<OverlayActionBar className="prepared-eating-dialog-actions" label={dialogLabel} actions={[
        { id: "cancel", label: t(strings.actions.cancel), onSelect: () => setTarget(undefined), disabled: busy },
        { id: "confirm", label: t(target?.kind === "undo" ? copy.confirmUndo : copy.confirmRecord), onSelect: () => formRef.current?.requestSubmit(), disabled: locked || (target?.kind === "record" && !validAmount), primary: true },
      ]} />}>
        <form ref={formRef} className="prepared-eating-dialog-body" id={formId} onSubmit={(event) => { event.preventDefault(); submitReview(); }}>
        <strong>{recipeName}</strong>
        <p>{formatShortDate(date)} · {mealSlotLabel(slotName)}</p>
        {target?.kind === "undo"
          ? <>
            <p>{t(copy.entry, { number: target.number, amount: shownAmount(target.receipt.quantity) })}</p>
            <p>{t(copy.undoEffect, { amount: shownAmount(target.receipt.quantity) })}</p>
          </>
          : target && <>
            <label htmlFor={amountId}>{t(copy.amount)}</label>
            <input id={amountId} aria-describedby={amountId + "-limit"} aria-invalid={!validAmount} inputMode="decimal" maxLength={64}
              value={amount} onChange={(event) => setAmount(event.target.value)} />
            <p id={amountId + "-limit"}>{t(validAmount ? copy.available : copy.amountLimit, { amount: shownAmount(target.batch.maximum) })}</p>
            <p>{t(copy.recordEffect)}</p>
          </>}
      </form>
    </ResponsiveDialog>
  </section>;
}
