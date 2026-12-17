import { useMemo, useSyncExternalStore, useState } from 'react';
import { createHostedAccount } from '@vrooli/api-base/hosted-account';
import { useMachineInventory } from '../../machines/useMachineSelection';
import { linkedTerms, providerLabel, useRentalClock } from '../../machines/rentalDeadlines';
import { RentalSummary, RentalTerms } from '../../machines/RentalTerms';
import { ExternalLink, Server, UserRound } from 'lucide-react';
import { ActionButton } from '../../../shared/components/ActionButton';
import { buildUrl } from '../../../lib/api-client';

export interface ProviderBilling {
  manage: string;
  receipts: string;
}

function focusReview(node: HTMLHeadingElement | null) {
  node?.focus();
}

function ProviderCharges({ billing, reviewing }: { billing: ProviderBilling; reviewing: boolean }) {
  const { manage, receipts } = billing;
  const { discovery, machines, retryDiscovery } = useMachineInventory('', true, true);
  const rows = discovery === 'ready' ? machines.flatMap(machine => {
    const rental = linkedTerms(machine);
    return rental ? [{ machine, rental }] : [];
  }) : [];
  const now = useRentalClock(machines);
  return <section className="provider-charges" aria-labelledby="billing-heading">
    <h4 ref={reviewing ? focusReview : undefined} tabIndex={-1} className="icon-text" id="billing-heading"><Server size={18} aria-hidden />Provider billing</h4>
    <p>Your provider bills you separately from Vrooli credits.</p>
    {discovery === 'ready' && <RentalSummary machines={machines} />}
    {rows.length ? <ul>{rows.map(({ machine, rental }) => <li key={machine.id}>
      <h5>{machine.name}</h5>
      <span>{providerLabel[rental.provider]}{rental.region && ' · ' + rental.region}</span>
      <RentalTerms rental={rental} now={now} />
    </li>)}</ul> : <p role="status">{discovery === 'loading' ? 'Checking linked machines…'
      : discovery === 'error' ? 'Couldn’t check linked machines.' : 'No linked rental terms could be verified.'}</p>}
    <p>Offline or unlinked rentals may still incur charges.</p>
    <div className="vega-account__actions">
      {(discovery === 'error' || machines.some(m => m.rental_unavailable)) && <ActionButton type="button" onClick={retryDiscovery}>Retry machine check</ActionButton>}
      <a href={manage} target="_blank" rel="noopener noreferrer">Open Compute Manager <ExternalLink size={14} aria-hidden /></a>
      <a href={receipts} target="_blank" rel="noopener noreferrer">Rental request lookup <ExternalLink size={14} aria-hidden /></a>
    </div>
  </section>;
}

export function VegaAccount({ billing }: { billing?: ProviderBilling }) {
  return <section className="vega-settings-panel vega-account" aria-labelledby="vega-account-heading">
    <h3 id="vega-account-heading" className="icon-text section-heading"><UserRound size={18} aria-hidden />Vrooli account</h3>
    <Connection billing={billing} />
  </section>;
}

const messages = {
  disconnected: 'Connect to check your plan and credit balance for one hour. Local monitoring works without an account.',
  denied: 'Sign-in declined. You can start again.',
  expired: 'Account access expired. Sign in again to refresh your details.',
  revoked: 'Account access was revoked. Sign in again to reconnect.',
};

function Connection({ billing }: { billing?: ProviderBilling }) {
  const account = useMemo(() => createHostedAccount(buildUrl('/auth/hosted/account'), 'vega'), []);
  const { view, failed, busy, disconnectFailed } = useSyncExternalStore(account.subscribe, account.getSnapshot);
  const { run } = account;
  const [reviewed, setReviewed] = useState<typeof view>();
  const confirm = view?.status === 'connected' && reviewed === view;
  const charges = billing && <ProviderCharges key={confirm ? 'disconnect' : 'account'} billing={billing} reviewing={confirm} />;
  const linked = view?.status === 'connected';
  const pending = view?.status === 'pending';
  if (view?.status === 'unsupported') return <><p role="status">
    Account sign-in isn’t enabled on this installation. Monitoring and local job checks are available without signing in.
  </p>{charges}</>;
  if (failed) return <>
    <p role="alert">{disconnectFailed
      ? 'Disconnect could not be confirmed. Access may still be active.'
      : 'Vega couldn’t verify your account. Check your connection and local access.'}</p>
    <ActionButton type="button" variant="secondary" disabled={!!busy} onClick={() => { void run(disconnectFailed ? 'disconnect' : 'resume'); }}>
      {disconnectFailed ? 'Retry disconnect' : 'Retry'}
    </ActionButton>
    {charges}
  </>;
  if (!view) return <p role="status">Checking account access…</p>;
  return <>
    {view.status === 'connected' ? <>
      <dl className="account-summary">
        <div><dt>Plan</dt><dd>{view.plan || 'Unavailable'}</dd></div>
        <div><dt>Balance</dt><dd>{view.balance}</dd></div>
        <div><dt>Subscription</dt><dd>{view.subscription || 'Unavailable'}</dd></div>
        {view.reference && <div><dt>Approved request</dt><dd><code>{view.reference}</code></dd></div>}
      </dl>
      <p>Read-only access ends at <time dateTime={new Date(view.expires).toISOString()}>{new Date(view.expires).toLocaleTimeString()}</time>.</p>
    </> : view.status === 'pending' ? <>
      <p>Match this reference in your browser before approving read-only access. Return here to finish.</p>
      <code>{new URL(view.url).hash.slice(1, 9)}</code>
      <a href={view.url} target="_blank" rel="noopener noreferrer">Continue in browser</a>
    </> : <p role="status">{messages[view.status]}</p>}
    {confirm && charges}
    {confirm ? <div className="account-disconnect">
      <p>Disconnect this Vega installation? Your subscription, linked machines and running rentals stay active.</p>
      <div className="vega-account__actions">
        <ActionButton type="button" variant="primary" disabled={!!busy} onClick={() => { setReviewed(undefined); }}>Keep connected</ActionButton>
        <ActionButton type="button" variant="secondary" disabled={!!busy} onClick={() => { setReviewed(undefined); void run('disconnect'); }}>Confirm disconnect</ActionButton>
      </div>
    </div> : <div className="vega-account__actions">
      <ActionButton type="button" variant="primary" disabled={!!busy} onClick={() => { void run(linked || pending ? 'resume' : 'begin'); }}>
        {linked || pending ? 'Refresh account' : 'Sign in to Vrooli'}
      </ActionButton>
      {(linked || pending) && <ActionButton type="button" disabled={busy === 'disconnect'} onClick={() => {
        if (pending) void run('disconnect');
        else setReviewed(view);
      }}>{pending ? 'Cancel sign-in' : 'Disconnect'}</ActionButton>}
    </div>}
    {!confirm && charges}
  </>;
}
