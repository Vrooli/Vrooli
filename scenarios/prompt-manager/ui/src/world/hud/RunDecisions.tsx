import { ExternalLink } from 'lucide-react'
import { isOwnerId } from '@/services/runIdentity'
import { useOwnerUrl } from '@/services/ownerUrl'
import type { RunDetails } from '@/services/heartbeatService'


// A run can have several review generations. Only the Hub can say which
// packet is current or whether the operator has already answered it.
export function RunDecisions({ run }: { run: Pick<RunDetails, 'id' | 'source' | 'status'> }) {
  if (run.source === 'heartbeat-attempt' || !isOwnerId(run.id)) return null
  return <ReviewHistory id={run.id} needsReview={run.status === 'needs_review'} />
}

function ReviewHistory({ id, needsReview }: { id: string; needsReview: boolean }) {
  const hub = useOwnerUrl('notification-hub')
  if (hub.isFetching) return <p role="status">Finding review history…</p>
  if (hub.isError || !hub.data) return <button type="button" className="pm-review-retry"
    onClick={() => void hub.refetch()}>Review history unavailable · Try again</button>
  return <a href={hub.data + '/history?' + new URLSearchParams({ run: id }).toString()} target="_blank" rel="noreferrer"
    title="Opens Notification Hub in a new tab">
    {needsReview ? 'Review changes in Notification Hub' : 'Review history in Notification Hub'}
    <ExternalLink aria-hidden="true" size={16} />
  </a>
}
