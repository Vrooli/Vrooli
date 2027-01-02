import { Code, ConnectError } from "@connectrpc/connect";
import { useEffect, useId, useRef, useState, type Ref } from "react";
import {
  previewShoppingPurchaseCorrection,
  recoverShoppingPurchase,
  type ShoppingPurchaseActual,
  type ShoppingPurchaseCorrectionPreview,
  type ShoppingPurchaseRecovery,
  type ShoppingPurchaseReview,
} from "../../api/planning";
import { strings } from "../../consts/strings";
import { selectors } from "../../consts/selectors";
import { useTranslation } from "../../i18n";
import { PurchaseFields, type PurchaseEdit } from "./ShoppingList";
import { formatShoppingQuantity } from "./shoppingLine";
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
    const value: unknown = JSON.parse(sessionStorage.getItem(key) ?? "null");
    if (!value || typeof value !== "object" || Array.isArray(value) || !("workspaceId" in value) || !("reviewId" in value)
      || value.workspaceId !== workspaceId || value.reviewId !== review.reviewId) return;
    if (!("replacementReviewId" in value) && !("lines" in value)) return { workspaceId, reviewId: review.reviewId };
    if (!("replacementReviewId" in value) || !("lines" in value) || typeof value.replacementReviewId !== "string"
      || !value.replacementReviewId || !Array.isArray(value.lines) || value.lines.length !== review.lines.length) return;
    const rawLines: unknown[] = value.lines;
    const lines = rawLines.filter((line): line is ShoppingPurchaseActual =>
      Boolean(line && typeof line === "object" && !Array.isArray(line)
      && "lineKey" in line && typeof line.lineKey === "string"
      && "itemId" in line && typeof line.itemId === "string"
      && "amount" in line && typeof line.amount === "string"
      && "unit" in line && typeof line.unit === "string"
      && "price" in line && typeof line.price === "string"
      && "omitted" in line && typeof line.omitted === "boolean"
      && (!("label" in line) || typeof line.label === "string")
      && (!("pickupId" in line) || typeof line.pickupId === "string")
      && (!("purchaseOnly" in line) || typeof line.purchaseOnly === "boolean")));
    if (lines.length === value.lines.length && lines.every((line, index) => {
      const original = review.lines.at(index);
      return original && line.lineKey === original.lineKey && line.itemId === original.itemId
    })) return {
      workspaceId,
      reviewId: review.reviewId,
      replacementReviewId: value.replacementReviewId,
      lines,
      ...( "expectedPreviewRevision" in value && typeof value.expectedPreviewRevision === "string"
        && { expectedPreviewRevision: value.expectedPreviewRevision }),
    };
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
  const [preview, setPreview] = useState<ShoppingPurchaseCorrectionPreview>();
  const [refreshOnly, setRefreshOnly] = useState(false);
  const [open, setOpen] = useState(Boolean(pending) || Boolean(initiallyOpen));
  const fieldset = useRef<HTMLFieldSetElement>(null);
  const firstAction = useRef<HTMLButtonElement>(null);
  const previewHeading = useRef<HTMLHeadingElement>(null);

  useEffect(() => {
    if (mode) fieldset.current?.focus();
  }, [mode]);
  useEffect(() => {
    if (preview) previewHeading.current?.focus();
  }, [preview]);

  const ready = edits.every((line) => line.omitted || (line.amount.trim() && line.unit.trim()));
  const changed = edits.some((line, index) => {
    const original = review.lines[index];
    return !original || line.omitted !== original.omitted
      || (!line.omitted && (line.amount.trim() !== original.amount || line.unit.trim() !== original.unit || line.price.trim() !== original.price));
  });

  function edit(lineKey: string, patch: Partial<PurchaseEdit>) {
    setError("");
    setEdits((current) => current.map((line) => line.lineKey === lineKey ? { ...line, ...patch } : line));
  }

  function clearPending() {
    setPending(undefined);
    try { sessionStorage.removeItem(storageKey); } catch { /* In-memory recovery can continue. */ }
  }

  function cancel() {
    setMode(undefined);
    setEdits(review.lines);
    setPreview(undefined);
    setError("");
    requestAnimationFrame(() => firstAction.current?.focus());
  }

  function correctionLines(): ShoppingPurchaseActual[] {
    return edits.map((line) => ({
      ...line,
      amount: line.omitted ? "" : line.amount.trim(),
      unit: line.unit.trim(),
      price: line.omitted ? "" : line.price.trim(),
    }));
  }

  const hasShortfall = preview?.stockImpacts.some((row) => Boolean(row.shortfall));

  async function submit() {
    if (!online || busy) return;
    if (!refreshOnly && !pending && mode === "correct") {
      if (!ready || !changed || hasShortfall) return;
      if (!preview) {
        await loadPreview();
        return;
      }
    }
    setError("");
    setBusy(true);
    let mustRefresh = refreshOnly;
    try {
      if (!refreshOnly) {
        const request = pending ?? {
          workspaceId, reviewId: review.reviewId,
          ...(mode === "correct" && {
            replacementReviewId: `shopping-review-${crypto.randomUUID()}`,
            expectedPreviewRevision: preview?.revision,
            lines: correctionLines(),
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
          setPreview(undefined);
          setError(failure.rawMessage);
        } else if (failure.code === Code.Aborted || failure.code === Code.NotFound) {
          clearPending();
          setPreview(undefined);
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

  async function loadPreview() {
    setError("");
    setBusy(true);
    try {
      setPreview(await previewShoppingPurchaseCorrection({ workspaceId, reviewId: review.reviewId, lines: correctionLines() }));
    } catch (failure) {
      if (failure instanceof ConnectError && (failure.code === Code.NotFound || failure.code === Code.Aborted)) {
        setRefreshOnly(true);
      }
      setError(failure instanceof ConnectError && [Code.InvalidArgument, Code.FailedPrecondition, Code.NotFound, Code.Aborted].includes(failure.code)
        ? failure.rawMessage : t(copy.previewFailed));
    } finally {
      setBusy(false);
    }
  }

  const date = new Date(review.createdAt);
  const timestamp = Number.isNaN(date.getTime()) ? "" : new Intl.DateTimeFormat(i18n.resolvedLanguage, { dateStyle: "medium", timeStyle: "short" }).format(date);
  const label = (line: ShoppingPurchaseActual) => line.label || labels.get(line.lineKey) || line.itemId;
  const receiptOnly = review.lines.every((line) => line.purchaseOnly || line.omitted || line.lineKey.startsWith("manual:"));
  const locked = busy || Boolean(pending) || refreshOnly;
  const title = t(historical ? copy.earlierTitle : copy.title);
  const primaryAction = refreshOnly ? copy.refresh : pending ? copy.retry : mode === "undo" ? copy.confirmUndo : preview ? copy.save : copy.preview;
  const busyAction = mode === "correct" && !pending && !refreshOnly ? copy.previewing : strings.groceries.saving;
  const quantity = (amount: string, unit: string) => formatShoppingQuantity(`${amount} ${unit}`);

  return <details className="groceries-recorded" open={open} onToggle={(event) => setOpen(event.currentTarget.open)}>
    <summary ref={summaryRef}>{title} {timestamp && <time dateTime={review.createdAt}>{timestamp}</time>}</summary>
    <div className="groceries-recorded-body">
      {historical && review.recoveredAt && <p>{t(review.replacementReviewId ? copy.earlierCorrected : copy.earlierUndone)}</p>}
      <ul data-testid={selectors.groceriesActions.purchaseReceipt} className="groceries-recorded-lines" aria-label={title}>
        {review.lines.map((line) => <li key={line.lineKey}>
          <strong>{label(line)}</strong>
          <span>{line.omitted ? t(strings.groceries.omitted) : quantity(line.amount, line.unit)}</span>
          {!line.omitted && line.price && <span>{t(strings.groceries.actualPriceValue, { price: line.price })}</span>}
          {!line.omitted && line.purchaseOnly && <span className="groceries-recorded-note">{t(strings.kitchenAcquisitions.purchaseOnly)}</span>}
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
          <p>{t(mode === "correct" ? copy.correctEffect : receiptOnly ? copy.undoReceiptOnly : copy.undoEffect)}</p>
          {mode === "correct" && edits.map((line) => <div key={line.lineKey}>
            <strong>{label(line)}</strong>
            {preview ? <p className="groceries-recorded-note">
              {line.omitted ? t(strings.groceries.omitted) : quantity(line.amount.trim(), line.unit.trim())}
              {!line.omitted && line.price.trim() && ` · ${t(strings.groceries.actualPriceValue, { price: line.price.trim() })}`}
            </p> : <PurchaseFields label={label(line)} edit={line} locked={locked} unitLocked={line.lineKey.startsWith("manual:")} onEdit={(patch) => edit(line.lineKey, patch)} />}
          </div>)}
          {preview && <section className="groceries-correction-impact" aria-labelledby={`${headingId}-preview`}>
            <h3 ref={previewHeading} id={`${headingId}-preview`} tabIndex={-1}>{t(copy.impactHeading)}</h3>
            {preview.stockImpacts.length === 0 ? <p>{t(copy.noStockChange)}</p> : <ul>
              {preview.stockImpacts.map((row) => {
                const related = review.lines.find((line) => line.itemId === row.itemId);
                return <li key={JSON.stringify([row.itemId, row.unit])}>
                  <strong>{row.label || (related ? label(related) : row.itemId)}</strong>
                  <dl>
                    <div><dt>{t(copy.measuredBefore)}</dt><dd>{quantity(row.stockBefore, row.unit)}</dd></div>
                    <div><dt>{t(copy.used)}</dt><dd>{quantity(row.recordedUse, row.unit)}</dd></div>
                    <div className={row.shortfall ? "groceries-correction-shortfall" : undefined}>
                      <dt>{t(row.shortfall ? copy.shortfall : copy.measuredAfter)}</dt>
                      <dd>{quantity(row.shortfall || row.stockAfter, row.unit)}</dd>
                    </div>
                  </dl>
                </li>;
              })}
            </ul>}
            {hasShortfall && <p role="status">{t(copy.resolveShortfall)}</p>}
          </section>}
          {error && <p role="alert" className="groceries-feedback groceries-feedback-error">{error}</p>}
          <div className="groceries-recorded-actions">
            <button className="groceries-primary-button" type="submit" disabled={!online || busy || (!locked && mode === "correct" && (!ready || !changed || hasShortfall))}>
              {t(busy ? busyAction : primaryAction)}
            </button>
            {preview && <button className="groceries-quiet-button" type="button" disabled={locked} onClick={() => { setPreview(undefined); fieldset.current?.focus(); }}>{t(copy.editCorrection)}</button>}
            <button className="groceries-quiet-button" type="button" disabled={locked} onClick={cancel}>{t(copy.cancel)}</button>
          </div>
        </fieldset>
      </form>}
      {!online && <p role="status">{t(strings.groceries.reconnect)}</p>}
    </div>
  </details>;
}
