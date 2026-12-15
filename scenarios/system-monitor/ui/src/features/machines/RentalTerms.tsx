import { Clock3 } from 'lucide-react';
import type { Machine } from '../../types';
import { cleanupState } from './rentalDeadlines';
import './RentalTerms.css';

export function RentalTerms({ rental, now }: { rental: NonNullable<Machine['rental']>; now: number }) {
  const { currency, monthly_minor: minor, cleanup_due_at: due } = rental;
  const format = new Intl.NumberFormat(undefined, { style: 'currency', currency, currencyDisplay: 'code' });
  const digits = format.resolvedOptions().maximumFractionDigits;
  const supported = Intl.supportedValuesOf;
  const price = digits !== undefined && typeof supported === 'function' && supported('currency').includes(currency)
    ? format.format(minor / 10 ** digits) : String(minor) + ' ' + currency + ' minor units';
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
