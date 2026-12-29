import { SupportReport } from './SupportReport'
import { useMemo, useState, useSyncExternalStore } from 'react'
import { buildApiUrl } from '@vrooli/api-base'
import { createHostedAccount } from '@vrooli/api-base/hosted-account'
import { Button } from '@vrooli/react-component-library/Button/2'
import { VROOLI_ACCOUNT_URL, VROOLI_PLANS_URL } from '@/lib/vrooliSite'

const messages = {
  disconnected: 'Sign in to see your Vrooli plan and credit balance for one hour.',
  expired: 'This connection expired. Sign in again to check your balance.',
  denied: 'You declined the request. You can start again.',
  revoked: 'Access was revoked. Sign in again to reconnect.',
}

// The parent keys the connection by local profile. Never send the local
// storage scope as an identity or share the projection between operators.
export function PlanAccess() {
  const account = useMemo(() => createHostedAccount(buildApiUrl('/api/v1/auth/hosted/account'), 'prompt-manager'), [])
  const { view, failed, busy, disconnectFailed } = useSyncExternalStore(account.subscribe, account.getSnapshot)
  const [confirm, setConfirm] = useState(false)
  const linked = view?.status === 'connected'
  const pending = view?.status === 'pending'
  const cancel = () => { setConfirm(false); void account.run('disconnect') }

  return <section aria-label="Vrooli account" className="pm-plan-access space-y-3 border-t border-border pt-4 text-sm">
    <h4 className="font-semibold">Vrooli account</h4>
    {failed ? <>
      <p role="alert">{disconnectFailed
        ? 'We couldn’t confirm the disconnect. Read-only access may still be active.'
        : 'We couldn’t verify your account. Check your connection and local access.'}</p>
      <Button type="button" variant="secondary" onClick={() => disconnectFailed ? cancel() : void account.run('resume')}>
        {disconnectFailed ? 'Retry disconnect' : 'Check again'}
      </Button>
    </> : !view ? <p role="status">{busy === 'disconnect' ? 'Disconnecting…' : 'Checking account access…'}</p>
      : view.status === 'unsupported' ? <p role="status">Account sign-in isn’t enabled here. Local features remain available.</p>
      : <>
        {view.status === 'connected' ? <>
          <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-2 rounded-xl bg-muted p-3 [&_dd]:break-words [&_dd]:text-right [&_dd]:font-semibold">
            <dt>Plan</dt><dd>{view.plan || 'Unavailable'}</dd>
            <dt>Subscription</dt><dd>{view.subscription || 'Unavailable'}</dd>
            <dt>Balance</dt><dd>{view.balance}</dd>
            {view.supporter && <><dt>Support</dt><dd>You support Vrooli</dd></>}
          </dl>
          <p>Read-only access ends at <time dateTime={new Date(view.expires).toISOString()}>{new Date(view.expires).toLocaleTimeString()}</time>.</p>
        </> : view.status === 'pending' ? <>
          <p role="status">Match this request in your browser before approving. Return here to finish.</p>
          <p>Request <code className="font-bold tracking-widest">{new URL(view.url).hash.slice(1, 9)}</code></p>
          <a className="inline-flex min-h-11 items-center font-semibold underline" href={view.url} target="_blank" rel="noopener noreferrer">Continue in browser</a>
        </> : <p role="status">{messages[view.status]}</p>}
        <p className="text-muted-foreground">This connection can’t spend credits or change your plan. Your agent provider may bill separately.</p>
        <div className="flex flex-wrap gap-2 [&_button]:min-h-11">
          {linked && confirm ? <>
            <p>Disconnect Prompt Manager on this installation? Your subscription and running agents will stay active.</p>
            <Button type="button" onClick={() => setConfirm(false)}>Keep connected</Button>
            <Button type="button" variant="secondary" onClick={cancel}>Confirm disconnect</Button>
          </> : <>
            <Button type="button" disabled={!!busy} onClick={() => void account.run(linked || pending ? 'resume' : 'begin')}>
              {linked || pending ? 'Refresh account' : 'Sign in to Vrooli'}
            </Button>
            {(linked || pending) && <Button type="button" variant="secondary" onClick={pending ? cancel : () => setConfirm(true)}>
              {pending ? 'Cancel sign-in' : 'Disconnect'}
            </Button>}
          </>}
        </div>
        <p className="pm-plan-links">
          <a href={VROOLI_ACCOUNT_URL} target="_blank" rel="noopener noreferrer">Manage billing and receipts on Vrooli</a>
          <span aria-hidden="true">·</span>
          <a href={VROOLI_PLANS_URL} target="_blank" rel="noopener noreferrer">Compare plans</a>
        </p>
      </>}
    <SupportReport area="account" status={disconnectFailed ? 'disconnect_unconfirmed'
      : failed ? 'verification_failed' : view?.status ?? 'checking'} />
  </section>
}
