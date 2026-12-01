import { Code, ConnectError } from "@connectrpc/connect";
import { useEffect, useId, useRef, useState, type Ref } from "react";
import {
  recoverShoppingPurchase,
  type ShoppingPurchaseActual,
  type ShoppingPurchaseRecovery,
  type ShoppingPurchaseReview,
} from "../../api/planning";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { PurchaseFields, type PurchaseEdit } from "./ShoppingList";
import "./recorded-purchase.css";

type Props = {
  review: ShoppingPurchaseReview;
  labels: ReadonlyMap<string, string>;
  workspaceId: string;
  online: boolean;
  initiallyOpen?: boolean;
  historical?: boolean;
  summaryRef?: Ref<HTMLElement>;
  onRecovered: () => Promise<void>;
};

function readPendingRecovery(key: string, workspaceId: string, review: ShoppingPurchaseReview): ShoppingPurchaseRecovery | undefined {
  try {
    const value = JSON.parse(sessionStorage.getItem(key) ?? "null") as ShoppingPurchaseRecovery | null;
    if (value?.workspaceId !== workspaceId || value.reviewId !== review.reviewId) return;
    if (value.replacementReviewId === undefined && value.lines === undefined) return value;
    if (typeof value.replacementReviewId !== "string" || !value.replacementReviewId || !Array.isArray(value.lines) || value.lines.length !== review.lines.length) return;
    const lines: (ShoppingPurchaseActual | null)[] = value.lines;
    if (lines.every((line, index) => {
      const original = review.lines.at(index);
      return line && original && line.lineKey === original.lineKey && line.itemId === original.itemId
        && typeof line.amount === "string" && typeof line.unit === "string" && typeof line.price === "string" && typeof line.omitted === "boolean";
    })) return value;
  } catch { /* The receipt can be reviewed without tab storage. */ }
}

export function RecordedPurchase({ review, labels, workspaceId, online, onRecovered, initiallyOpen, historical, summaryRef }: Props) {
  const { t, i18n } = useTranslation();
  const copy = strings.recordedPurchase;
  const headingId = useId();
  const storageKey = `nutrition-planner.groceries.purchase-recovery:${workspaceId}:${review.reviewId}`;
  const [pending, setPending] = useState(() => historical ? undefined : readPendingRecovery(storageKey, workspaceId, review));
  const [mode, setMode] = useState<"undo" | "correct" | undefined>(() => pending ? (pending.replacementReviewId ? "correct" : "undo") : undefined);
  const [edits, setEdits] = useState(() => pending?.lines ?? review.lines);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [refreshOnly, setRefreshOnly] = useState(false);
  const [open, setOpen] = useState(Boolean(pending) || Boolean(initiallyOpen));
  const fieldset = useRef<HTMLFieldSetElement>(null);
  const firstAction = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    if (mode) fieldset.current?.focus();
  }, [mode]);

  const ready = edits.every((line) => line.omitted || (line.amount.trim() && line.unit.trim()));
  const changed = edits.some((line, index) => {
    const original = review.lines[index];
    return !original || line.omitted !== original.omitted
      || (!line.omitted && (line.amount.trim() !== original.amount || line.unit.trim() !== original.unit || line.price.trim() !== original.price));
  });

  function edit(lineKey: string, patch: Partial<PurchaseEdit>) {
    setEdits((current) => current.map((line) => line.lineKey === lineKey ? { ...line, ...patch } : line));
  }

  function clearPending() {
    setPending(undefined);
    try { sessionStorage.removeItem(storageKey); } catch { /* In-memory recovery can continue. */ }
  }

  function cancel() {
    setMode(undefined);
    setEdits(review.lines);
    setError("");
    requestAnimationFrame(() => firstAction.current?.focus());
  }

  async function submit() {
    if (!online || busy || (!refreshOnly && !pending && mode === "correct" && (!ready || !changed))) return;
    setError("");
    setBusy(true);
    let mustRefresh = refreshOnly;
    try {
      if (!refreshOnly) {
        const request = pending ?? {
          workspaceId, reviewId: review.reviewId,
          ...(mode === "correct" && {
            replacementReviewId: `shopping-review-${crypto.randomUUID()}`,
            lines: edits.map((line): ShoppingPurchaseActual => ({
              ...line,
              amount: line.omitted ? "" : line.amount.trim(),
              unit: line.unit.trim(),
              price: line.omitted ? "" : line.price.trim(),
            })),
          }),
        };
        setPending(request);
        try { sessionStorage.setItem(storageKey, JSON.stringify(request)); } catch { /* Keep the exact request in this component. */ }
        await recoverShoppingPurchase(request);
        clearPending();
      }
      mustRefresh = true;
      setRefreshOnly(true);
      await onRecovered();
      setRefreshOnly(false);
      cancel();
    } catch (failure) {
      if (mustRefresh) {
        setError(t(copy.refreshFailed));
      } else if (failure instanceof ConnectError) {
        if (failure.code === Code.InvalidArgument || failure.code === Code.FailedPrecondition) {
          clearPending();
          setError(failure.rawMessage);
        } else if (failure.code === Code.Aborted || failure.code === Code.NotFound) {
          clearPending();
          setRefreshOnly(true);
          setError(failure.rawMessage);
        } else {
          setError(t(copy.retryHelp));
        }
      } else {
        setError(t(copy.retryHelp));
      }
    } finally {
      setBusy(false);
    }
  }

  const date = new Date(review.createdAt);
  const timestamp = Number.isNaN(date.getTime()) ? "" : new Intl.DateTimeFormat(i18n.resolvedLanguage, { dateStyle: "medium", timeStyle: "short" }).format(date);
  const label = (line: ShoppingPurchaseActual) => line.label || labels.get(line.lineKey) || line.itemId;
  const onlyManual = review.lines.every((line) => line.lineKey.startsWith("manual:"));
  const locked = busy || Boolean(pending) || refreshOnly;
  const title = t(historical ? copy.earlierTitle : copy.title);

  return <details className="groceries-recorded" open={open} onToggle={(event) => setOpen(event.currentTarget.open)}>
    <summary ref={summaryRef}>{title} {timestamp && <time dateTime={review.createdAt}>{timestamp}</time>}</summary>
    <div className="groceries-recorded-body">
      {historical && review.recoveredAt && <p>{t(review.replacementReviewId ? copy.earlierCorrected : copy.earlierUndone)}</p>}
      <ul className="groceries-recorded-lines" aria-label={title}>
        {review.lines.map((line) => <li key={line.lineKey}>
          <strong>{label(line)}</strong>
          <span>{line.omitted ? t(strings.groceries.omitted) : `${line.amount} ${line.unit}`}</span>
          {!line.omitted && line.price && <span>{t(strings.groceries.actualPriceValue, { price: line.price })}</span>}
        </li>)}
      </ul>
      {!historical && !review.recoveryAvailable && <p>{t(copy.noStockHistory)}</p>}
      {!historical && review.recoveryAvailable && !mode && <div className="groceries-recorded-actions">
        <button className="groceries-quiet-button" type="button" ref={firstAction} disabled={!online} onClick={() => setMode("correct")}>{t(copy.correct)}</button>
        <button className="groceries-text-button" type="button" disabled={!online} onClick={() => setMode("undo")}>{t(copy.undo)}</button>
      </div>}
      {mode && <form onSubmit={(event) => { event.preventDefault(); void submit(); }}>
        <fieldset className="groceries-recorded-editor" ref={fieldset} tabIndex={-1} aria-labelledby={headingId}>
          <legend id={headingId}>{t(mode === "undo" ? copy.undoTitle : copy.correct)}</legend>
          <p>{t(onlyManual ? strings.manualGroceries.purchaseEffect : mode === "undo" ? copy.undoEffect : copy.correctEffect)}</p>
          {mode === "correct" && edits.map((line) => <div key={line.lineKey}>
            <strong>{label(line)}</strong>
            <PurchaseFields label={label(line)} edit={line} locked={locked} unitLocked={line.lineKey.startsWith("manual:")} onEdit={(patch) => edit(line.lineKey, patch)} />
          </div>)}
          {error && <p role="alert" className="groceries-feedback groceries-feedback-error">{error}</p>}
          <div className="groceries-recorded-actions">
            <button className="groceries-primary-button" type="submit" disabled={!online || busy || (!locked && mode === "correct" && (!ready || !changed))}>
              {busy ? t(strings.groceries.saving) : t(refreshOnly ? copy.refresh : pending ? copy.retry : mode === "undo" ? copy.confirmUndo : copy.save)}
            </button>
            <button className="groceries-quiet-button" type="button" disabled={locked} onClick={cancel}>{t(copy.cancel)}</button>
          </div>
        </fieldset>
      </form>}
      {!online && <p role="status">{t(strings.groceries.reconnect)}</p>}
    </div>
  </details>;
}
