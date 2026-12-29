import { SupportReport } from './SupportReport'
import './localAccount.css'
import { PlanAccess } from './PlanAccess'
import { Fragment, lazy, Suspense, useEffect, useRef, useState } from 'react'
import type { LocalProfile } from './localProfile'
import { useLocalProfile } from './localProfile'

const TeamUsage = lazy(() => import('./TeamUsage'))

function UsagePanel({ scope }: { scope:string }) {
  const [open, setOpen] = useState(false)
  return <details className="border-t border-border text-sm" onToggle={event => setOpen(event.currentTarget.open)}>
    <summary className="cursor-pointer py-3 font-semibold">Team usage and estimates</summary>
    {open && <Suspense fallback={<p role="status">Loading usage…</p>}><TeamUsage scope={scope}/></Suspense>}
  </details>
}

export function LocalAccount() {
  const { profile, error, failure, refresh } = useLocalProfile()
  return (
    <section aria-label="Account" className="pm-local-account space-y-2">
      <h3 className="font-semibold">This device</h3>
      <p role="status" className="text-sm font-medium">
        {profile ? profile.kind === 'operator' ? 'Verified local operator' : 'Local profile' :
          failure === 'session' ? 'Session needs attention' :
          failure === 'offline' ? 'Reconnecting to Prompt Manager…' :
          error ? 'Profile unavailable' : 'Checking this device…'}
      </p>
      <p className="text-sm text-muted-foreground">
        {failure === 'session' ? 'Check your local Vrooli sign-in, then check your profile again. Saved chats are paused.' :
          failure === 'offline' ? 'Saved chats are paused. This device will retry automatically.' :
          error ? 'Saved chats are paused until this device can check your profile.' :
          !profile ? 'Checking whether saved chats are available.' :
          profile.temporary ? 'Browser storage is unavailable. Chat shortcuts may disappear when you leave this page.' :
          profile.kind === 'operator' ? 'Chat shortcuts are saved for this operator in this browser. Drafts stay in this tab.' :
          'People who share this browser profile can see its local chats. Drafts stay in this tab.'}
      </p>
      <button type="button" className="min-h-11 rounded-lg border border-border px-4 text-sm font-semibold" onClick={refresh}>
        Check profile
      </button>
      {!profile && error && <SupportReport area="profile" status="unavailable" />}
      {profile && <Fragment key={profile.scope}>
        {profile.kind === 'operator' ? <><PlanAccess /><UsagePanel scope={profile.scope}/></> :
          <p className="text-sm text-muted-foreground">A verified local operator is needed to connect a Vrooli account. You can use local features without signing in.</p>}
        {profile.kind === 'device' && <SupportReport area="profile" status="device_only" />}
        {!profile.temporary && <OldChats profile={profile} />}
      </Fragment>}
    </section>
  )
}

function OldChats({ profile }: { profile: LocalProfile }) {
  const check = useRef<AbortController | null>(null)
  const [report, setReport] = useState('')
  const [busy, setBusy] = useState(false)
  useEffect(() => () => check.current?.abort(), [])
  async function inspect() {
    const request = new AbortController()
    check.current = request
    setBusy(true)
    setReport('Checking saved destinations…')
    try {
      const { checkOldChats } = await import('./checkOldChats')
      const signal = AbortSignal.any([request.signal, AbortSignal.timeout(30000)])
      const { matched, conflicts, pending, unresolved } = await checkOldChats(localStorage, profile.storage, signal)
      if (!request.signal.aborted) setReport(matched + conflicts + pending + unresolved === 0
        ? 'No older chats found in this browser.'
        : `${matched} verified destination${matched === 1 ? '' : 's'} · ${conflicts} conflicts · ${pending} pending records · ${unresolved} unverified. Ownership remains unknown. Nothing was imported or sent.`)
    } catch {
      if (!request.signal.aborted) setReport('Could not check this browser. Saved chats are unchanged.')
    } finally {
      if (!request.signal.aborted) setBusy(false)
    }
  }
  return <details className="border-t border-border text-sm">
    <summary className="cursor-pointer py-3 font-medium">Chats from earlier versions</summary>
    <p className="text-muted-foreground">Check where older chats in this browser lead. This won’t open messages or change saved chats.</p>
    <button type="button" disabled={busy} onClick={() => void inspect()} className="min-h-11 font-semibold">Check older chats</button>
    <p role="status">{report}</p>
  </details>
}
