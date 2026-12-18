import { useState } from "react";
import type { CheckoutBudget, CheckoutBudgetReview } from "../../api/planning";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";

const copy = strings.week.checkoutBudget;

export function WeekCheckoutBudget({ busy, onDraft, expanded }: {
  busy: boolean;
  expanded?: boolean;
  onDraft: (budget: CheckoutBudget) => void;
}) {
  const { t } = useTranslation();
  const [amount, setAmount] = useState("");
  const [currency, setCurrency] = useState("");
  const body = <>
    <p className="my-2 text-sm text-app-muted-foreground">{t(copy.help)}</p>
    <form className="flex flex-wrap items-end gap-3" onSubmit={(event) => {
      event.preventDefault();
      onDraft({ amount: amount.trim().replace(",", "."), currency: currency.trim().toUpperCase() });
    }}>
      <label className="grid w-40 gap-1 text-sm">
        {t(copy.amount)}
        <input className="min-w-0 rounded-md border bg-app-surface p-2" inputMode="decimal" maxLength={32} required value={amount} onChange={(event) => setAmount(event.target.value)} />
      </label>
      <label className="grid w-28 gap-1 text-sm">
        {t(copy.currency)}
        <input className="min-w-0 rounded-md border bg-app-surface p-2" autoCapitalize="characters" maxLength={3} pattern="[A-Za-z]{3}" required value={currency} onChange={(event) => setCurrency(event.target.value)} />
      </label>
      <button className="week-primary-button" type="submit" disabled={busy}>{t(copy.draft)}</button>
    </form>
  </>;
  return expanded ? body : <details className="rounded-lg border bg-app-surface p-4">
    <summary className="cursor-pointer font-semibold">{t(copy.heading)}</summary>
    {body}
  </details>;
}

export function WeekCheckoutBudgetReview({ review, stale, busy, onRetry, onUsePreference }: {
  review: CheckoutBudgetReview;
  stale: boolean;
  busy: boolean;
  onRetry: () => void;
  onUsePreference: () => void;
}) {
  const { t } = useTranslation();
  const status = stale ? copy.reviewAgain : {
    within_budget: copy.within,
    over_budget: copy.over,
    incomplete: copy.incomplete,
  }[review.status];
  return <section className="rounded-lg border bg-app-surface-muted p-4" aria-label={t(copy.heading)}>
    <h2 className="font-semibold">{t(copy.limit, { amount: review.amount, currency: review.currency })}</h2>
    <p className="mt-1" role="status">{t(status)}</p>
    {!stale && <>
      {review.knownAmount !== undefined && <p className="mt-1 text-sm">{t(copy.known, { amount: review.knownAmount, currency: review.currency })}</p>}
      {Boolean(review.unknownItems?.length) && <div className="mt-2 text-sm">
        <p>{t(copy.unknownItems)}</p>
        <ul className="ms-5 list-disc">{review.unknownItems?.map((item, index) => <li key={`${item}-${index}`}>{item}</li>)}</ul>
      </div>}
      {Boolean(review.unknownSlots) && <p className="mt-2 text-sm">{t(copy.unknownSlots, { count: review.unknownSlots })}</p>}
    </>}
    <div className="mt-3 flex flex-wrap gap-2">
      <button type="button" className="week-quiet-button" disabled={busy} onClick={onRetry}>{t(copy.retry)}</button>
      <button type="button" className="week-quiet-button" disabled={busy} onClick={onUsePreference}>{t(copy.usePreference)}</button>
    </div>
  </section>;
}
