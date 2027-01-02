import type { HostedView } from '@vrooli/api-base/hosted-account'
import { Download } from 'lucide-react'
import { useLocalProfile } from './localProfile'

type Diagnostic =
  | { area: 'account'; status: HostedView['status'] | 'checking' | 'verification_failed' | 'disconnect_unconfirmed' }
  | { area: 'usage'; status: 'team_list_unavailable' | 'usage_unverified' }
  | { area: 'profile'; status: 'unavailable' | 'device_only' }
  | { area: 'settings'; status: 'ready' }

// Construct from known status codes only. Never serialize service responses,
// request errors, storage keys or the current URL into a support attachment.
export function SupportReport({ area, status }: Diagnostic) {
  const { profile } = useLocalProfile()
  const preview = JSON.stringify({
    schema: 'prompt-manager.support/v1',
    area,
    status,
    profile: profile?.kind ?? 'unverified',
    shortcuts: !profile ? 'unknown' : profile.temporary ? 'temporary' : 'browser',
  }, null, 2)
  return <details className="pm-support-report">
    <summary>{area === 'usage' ? 'Usage support report' : area === 'settings' ? 'Settings support report' : 'Support report'}</summary>
    <p>Review the entire file below. Download it to share with support yourself. Nothing is sent automatically.</p>
    <pre>{preview}</pre>
    <a download="prompt-manager-support.json" href={'data:application/json;charset=utf-8,' + encodeURIComponent(preview)}>
      <Download size={18} aria-hidden="true" /> Download report
    </a>
  </details>
}
