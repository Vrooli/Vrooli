import { useEffect, useState } from "react";
import type { fetchSpendReceipt, previewInstance } from "../api/compute";
import { strings } from "../consts/strings";
import { milliseconds } from "../features/provider-setup/priceEvidence";
import { useTranslation } from "../i18n";

const copy = strings.pages.request;
type Quote = Awaited<ReturnType<typeof previewInstance>>;
export type Receipt = NonNullable<Awaited<ReturnType<typeof fetchSpendReceipt>>["receipt"]>;
// Historical receipts may be expired. Only a current quote can authorize
// an order, but both views need consistent amounts and a usable source.
export function hasPriceEvidence(quote: Quote | Receipt) {
  const observed = milliseconds(quote.observedAt);
  if (!quote.sourceUrl || !URL.canParse(quote.sourceUrl)) return false;
  const source = new URL(quote.sourceUrl);
  return (
    source.protocol === "https:" && !source.username && !source.password &&
    !!quote.offerId?.trim() &&
    !!quote.currency?.trim() &&
    !!quote.taxBasis?.trim() &&
    !!quote.sourceVersion?.trim() &&
    observed > 0 && observed <= Date.now() && milliseconds(quote.expiresAt) > observed &&
    quote.serverMinorPerMonth >= 0n &&
    quote.ipv4MinorPerMonth >= 0n &&
    quote.serverMinorPerMonth + quote.ipv4MinorPerMonth === quote.totalMinorPerMonth
  );
}

export function minor(value: bigint, currency: string) {
  const whole = value / 100n;
  const fraction = (value % 100n).toString().padStart(2, "0");
  return `${currency} ${whole}.${fraction}`;
}

export function formatTimestamp(value?: { seconds: bigint; nanos: number }) {
  if (!value) return "—";
  return new Date(Number(value.seconds) * 1000 + value.nanos / 1_000_000).toLocaleString();
}

export function isTerminal(receipt: Receipt) {
  return ["fulfilled", "refused", "abandoned"].includes(receipt.requestState);
}

export function SpendReceipt({ receipt, heading = "request-heading" }: { receipt: Receipt; heading?: string }) {
  const { t } = useTranslation();
  const hasPriceObservation = hasPriceEvidence(receipt);
  const expires = milliseconds(receipt.expiresAt);
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    if (!hasPriceObservation || expires <= now) return;
    const timer = window.setTimeout(() => setNow(Date.now()), Math.min(Math.ceil(expires - now), 2147483647));
    return () => window.clearTimeout(timer);
  }, [expires, hasPriceObservation, now]);
  const fresh = hasPriceObservation && expires > now;
  return (
    <article data-testid="spend-receipt" className="grid gap-space-sm" aria-labelledby={heading}>
      <p>
        {t(copy.receiptKey)}: <code dir="ltr">{receipt.idempotencyKey}</code>
      </p>
      <p>
        {t(copy.decision)}: <strong>{receipt.admissionDecision}</strong> · {t(copy.quoteState)}:{" "}
        {receipt.quoteState}
      </p>
      <p>
        {t(copy.requestState)}: {receipt.requestState || t(copy.unknown)}
      </p>
      {receipt.instanceId && (
        <p>
          {t(copy.instance)}: <code>{receipt.instanceId}</code>
        </p>
      )}
      <p>
        {t(copy.providerOffer)}: {receipt.provider} / {receipt.offerId}
      </p>
      <p>
        {t(copy.selection)}: {receipt.size} · {receipt.region} · {receipt.term} ·{" "}
        {t(receipt.ipv4 ? copy.ipv4Included : copy.ipv4Excluded)}
      </p>
      {!hasPriceObservation && <p role="status">{t(copy.priceUnavailable)}</p>}
      <dl className="grid grid-cols-[minmax(0,1fr)_auto] gap-x-4 gap-y-1 text-sm">
        {receipt.payerReference && <><dt>{t(copy.payerReference)}</dt><dd><bdi className="font-mono">{receipt.payerReference}</bdi></dd></>}
        {hasPriceObservation && (
          <>
            <dt>{t(copy.serverCost)}</dt>
            <dd>{minor(receipt.serverMinorPerMonth, receipt.currency)}</dd>
            <dt>{t(copy.ipv4Cost)}</dt>
            <dd>{minor(receipt.ipv4MinorPerMonth, receipt.currency)}</dd>
            <dt className="font-semibold">{t(copy.totalCost)}</dt>
            <dd className="font-semibold">{minor(receipt.totalMinorPerMonth, receipt.currency)}</dd>
          </>
        )}
        <dt>{t(copy.cap)}</dt>
        <dd>{receipt.capCurrency && receipt.capMonthlyMinor >= 0n ? minor(receipt.capMonthlyMinor, receipt.capCurrency) : t(copy.unknown)}</dd>
        <dt>{t(copy.taxBasis)}</dt>
        <dd>{receipt.taxBasis || t(copy.unknown)}</dd>
        <dt>{t(copy.cap)} · {t(copy.taxBasis)}</dt>
        <dd>{receipt.capTaxBasis || t(copy.unknown)}</dd>
      </dl>
      {(receipt.quoteReason || receipt.admissionReason) && (
        <p>
          <strong>{t(copy.reason)}:</strong> {receipt.admissionReason || receipt.quoteReason}
        </p>
      )}
      {hasPriceObservation && (
        <>
          <p>
            {t(copy.source)}:{" "}
            <a className="underline" href={receipt.sourceUrl} target="_blank" rel="noreferrer">
              {receipt.sourceUrl}
            </a>
          </p>
          <p>
            {t(copy.sourceVersion)}: <code>{receipt.sourceVersion}</code>
          </p>
        </>
      )}
      {hasPriceObservation && (
        <p>
          {t(copy.observed)}: {formatTimestamp(receipt.observedAt)} · {t(copy.expires)}:{" "}
          {formatTimestamp(receipt.expiresAt)} · {t(fresh ? copy.fresh : copy.expired)}
        </p>
      )}
      <p className="text-sm text-muted">
        {t(
          isTerminal(receipt) ? copy.receiptNote : copy.receiptPending,
        )}
      </p>
    </article>
  );
}
