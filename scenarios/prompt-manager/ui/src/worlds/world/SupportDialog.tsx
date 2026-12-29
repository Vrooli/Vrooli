import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { Check, ExternalLink, Heart } from 'lucide-react'
import { Dialog } from '@vrooli/react-component-library/Dialog/1'
import type { SupportView } from '@/components/account/useSupport'
import { VROOLI_PLANS_URL } from '@/lib/vrooliSite'

const included = [
  'The Honeywood world in autumn colors',
  'The Midnight skin and celebration twirl',
  'Every future supporter object and dance for these worlds',
]

export interface SupportDialogProps {
  supporter: boolean
  previewing?: string | null
  /** Set while this computer is not signed in. */
  signInUrl?: string
  onClose: () => void
  onPreview?: () => void
  onCheck: () => Promise<SupportView>
}

export function SupportDialog({ supporter, previewing, signInUrl, onClose, onPreview, onCheck }: SupportDialogProps) {
  const [checked, setChecked] = useState<string>()
  const [checking, setChecking] = useState(false)
  // A payment, refund or sign-in in another tab supersedes the last check.
  useEffect(() => { setChecked(undefined) }, [supporter, signInUrl])
  const status = checked ?? (supporter
    ? 'You support Vrooli. The supporter collection is open.'
    : 'This computer has no record of support yet.')
  const check = async () => {
    setChecking(true)
    try {
      const view = await onCheck()
      setChecked(view.supporter ? undefined : view.signedIn
        ? 'vrooli.com has no support payment or paid plan for this account.'
        : 'This computer is not signed in. Sign in, then check again.')
    } catch {
      setChecked('vrooli.com could not be reached. Try again later.')
    } finally {
      setChecking(false)
    }
  }
  return (
    <Dialog open onClose={onClose} title="Support Vrooli" closeLabel="Close support" fullScreenMobile
      panelClassName="pm-world-dialog pm-support-dialog">
      <div className="pm-world-support">
        <p className="pm-world-support-lead">
          Worlds is free for local conversations, tasks and agents. Support is optional and keeps the world
          collection growing. Paid Vrooli plans and one-time support include the supporter collection as a
          thank-you.
        </p>
        <section aria-label="Included with support">
          <h3>Supporter collection</h3>
          <ul>
            {included.map(item => <li key={item}><Check size={16} aria-hidden="true" />{item}</li>)}
          </ul>
          <p className="pm-world-support-note">
            You can always make your own art and keep using the free worlds. Declining never limits local work.
          </p>
        </section>
        <p className="pm-world-support-status" role="status">{checking ? 'Asking vrooli.com…' : status}</p>
        <div className="pm-world-support-actions">
          {signInUrl && (
            <a className="pm-worlds-button" href={signInUrl} target="_blank" rel="noopener noreferrer">
              Sign this computer in
            </a>
          )}
          <Link className="pm-worlds-button" to="/account" onClick={onClose}>
            <Heart size={16} aria-hidden="true" />Open account and plans
          </Link>
          <a className="pm-worlds-button" data-variant="quiet" href={VROOLI_PLANS_URL} target="_blank" rel="noopener noreferrer">
            <ExternalLink size={15} aria-hidden="true" />Review plans on Vrooli
          </a>
          <button type="button" className="pm-worlds-button" data-variant="quiet" onClick={() => { void check() }} disabled={checking}>
            Check again
          </button>
          {onPreview && (
            <button type="button" className="pm-worlds-button" data-variant="quiet" onClick={() => {
              onPreview()
              onClose()
            }}>
              {previewing ? 'Stop previewing Honeywood' : 'Preview Honeywood'}
            </button>
          )}
        </div>
        <p className="pm-world-support-fine">
          Payment, receipts and cancellation stay on vrooli.com. No payment is collected from this dialog.
        </p>
      </div>
    </Dialog>
  )
}
