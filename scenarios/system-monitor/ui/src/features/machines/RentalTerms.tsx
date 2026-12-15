import { Clock3 } from 'lucide-react';
import type { Machine } from '../../types';
import { cleanupState, linkedTerms } from './rentalDeadlines';
import './RentalTerms.css';

type Terms = NonNullable<Machine['rental']>;
const currencies = new Set(Intl.supportedValuesOf?.('currency'));
const formats = new Map<string, Intl.NumberFormat>();

function monthlyPrice(currency: string, minor: bigint) {
  const fallback = `${String(minor)} ${currency} minor units`;
  if (!currencies.has(currency)) return fallback;
  let format = formats.get(currency);
  if (!format) {
    format = new Intl.NumberFormat(undefined, { style: 'currency', currency, currencyDisplay: 'code' });
    formats.set(currency, format);
  }
  const digits = format.resolvedOptions().maximumFractionDigits;
  if (digits === undefined) return fallback;
  const amount = Number(minor) / 10 ** digits;
  if (!Number.isSafeInteger(Number(minor)) || BigInt(amount.toFixed(digits).replace('.', '')) !== minor) return fallback;
  return format.format(amount);
}

export function RentalSummary({ machines }: { machines: Machine[] }) {
  const groups = new Map<string, { currency: string; basis: Terms['tax_basis']; owner: boolean; minor: bigint }>();
  let count = 0;
  for (const machine of machines) {
    const rental = linkedTerms(machine);
    if (!rental) continue;
    const { currency, tax_basis: basis } = rental;
    const owner = rental.provider === 'adopted-vps';
    const key = `${currency}-${basis}-${String(owner)}`;
    const group = groups.get(key) ?? { currency, basis, owner, minor: 0n };
    group.minor += BigInt(rental.monthly_minor);
    groups.set(key, group);
    count++;
  }
  const missing = Array.from(new Set(machines.filter(m => m.rental_unavailable).map(m => m.name)));
  const notice = missing.length > 0 && <p className="rental-missing" role="status">
    Couldn’t verify rates or cleanup dates for {missing.join(', ')}. Check Manage rentals for possible charges.
  </p>;
  if (count < 2) return notice;
  return <section className="rental-summary" aria-label="Linked monthly estimates">
    <b>{missing.length ? 'Partial monthly estimates' : 'Monthly estimates'} · {count} linked machines</b>
    <dl>{Array.from(groups, ([key, group]) => <div key={key}>
      <dt>{group.owner ? 'Owner estimate' : 'Approved rate'} · {group.basis}</dt>
      <dd>{monthlyPrice(group.currency, group.minor)}</dd>
    </div>)}</dl>
    {notice}
    <small>Based on saved rates. Offline and unlinked machines may cost extra.</small>
  </section>;
}

export function RentalTerms({ rental, now }: { rental: NonNullable<Machine['rental']>; now: number }) {
  const { currency, monthly_minor: minor, cleanup_due_at: due } = rental;
  const price = monthlyPrice(currency, BigInt(minor));
  const state = cleanupState(due, now);
  return <div className="fleet-terms">
    <strong>{price}/month</strong>
    <span>{rental.provider === 'adopted-vps' ? 'Owner estimate' : 'Approved estimate'} · {rental.tax_basis} · {new Date(rental.price_observed_at).toLocaleDateString()}</span>
    {due && state && <div className="fleet-deadline" data-state={state} role="status">
      <Clock3 size={16} aria-hidden />
      <div>
        <b>{state === 'overdue' ? 'Cleanup overdue' : state === 'soon' ? 'Cleanup within 30 minutes' : 'Cleanup due'}</b>
        <time dateTime={due}>{new Date(due).toLocaleString()}</time>
        {state === 'overdue' ? 'Billing may continue. Check Compute Manager.'
          : state === 'soon' ? 'Save your results before cleanup. Confirm release in Compute Manager.'
          : 'Check provider release to confirm billing has stopped.'}
      </div>
    </div>}
  </div>;
}
