import { ExternalLink, History, Inbox, RefreshCw } from 'lucide-react'
import { createClient } from '@connectrpc/connect'
import { createScenarioConnectTransport } from '@vrooli/api-base'
import { ConversationsService, ListAsksRequest_Order } from '@vrooli/proto-types/notification-hub/v1/conversations/conversations_pb'
import { useQuery } from '@tanstack/react-query'
import { resolvePromptManagerConnectBase } from '@/lib/api/core'
import { useOwnerUrl } from '@/services/ownerUrl'

const client = createClient(ConversationsService, createScenarioConnectTransport({ baseUrl: `${resolvePromptManagerConnectBase()}/embedded/notification-hub` }))

export function useAttentionRequests() {
  const hub = useOwnerUrl('notification-hub')
  const requests = useQuery({ queryKey: ['attention', 'awaiting'], queryFn: ({ signal }) => client.listAsks({ stateFilter: 'awaiting', limit: 25, order: ListAsksRequest_Order.ATTENTION }, { signal }), retry: false, refetchOnWindowFocus: true, refetchInterval: 15000 })
  return { hub, requests }
}

export default function Attention() {
  const { hub, requests } = useAttentionRequests()
  const url = hub.data
  return <section className="pm-decisions" aria-label="Attention requests">
    <div className="pm-attention-intro"><div><strong>Needs your attention</strong><p>Questions from your agents and other apps appear here. Open a request to review its evidence and answer in Notification Hub.</p></div><Inbox aria-hidden="true" /></div>
    {requests.isPending ? <p role="status">Looking for requests…</p> : requests.isError ? <div className="pm-attention-state" role="alert"><strong>Requests couldn’t be loaded</strong><p>Sign in to Notification Hub or try again. Requests may still be waiting.</p><button type="button" onClick={() => void requests.refetch()}><RefreshCw />Try again</button></div> : <>
      <div className="pm-attention-heading"><h3>Waiting · {requests.data.totalAwaiting}</h3><button type="button" onClick={() => void requests.refetch()} aria-label="Refresh requests"><RefreshCw /></button></div>
      {requests.data.asks.length === 0 ? <div className="pm-attention-state"><strong>All clear</strong><p>No requests are waiting for you.</p></div> : <ul className="pm-attention-list">{requests.data.asks.map(ask => <li key={ask.id}>{url ? <a href={`${url}/asks/${encodeURIComponent(ask.id)}`} target="_blank" rel="noreferrer"><span className="pm-attention-icon"><Inbox aria-hidden="true" /></span><span><small>{ask.sender || ask.source || 'Request'}{ask.state === 'escalated' ? ' · Escalated' : ''}</small><strong>{ask.question || ask.title}</strong>{ask.bigPicture && <span>{ask.bigPicture}</span>}</span><ExternalLink aria-hidden="true" /></a> : <div className="pm-attention-row"><span><small>{ask.sender || ask.source || 'Request'}</small><strong>{ask.question || ask.title}</strong></span></div>}</li>)}</ul>}
      {requests.data.nextCursor && <p>Showing the first {requests.data.asks.length} requests. Open Notification Hub to see the rest.</p>}
    </>}
    {hub.isFetching ? <p role="status">Finding Notification Hub…</p> : hub.isError || !url ? <div className="pm-attention-state" role="alert"><p>Couldn’t reach Notification Hub.</p><button type="button" onClick={() => void hub.refetch()}>Try link again</button></div> : <nav className="pm-attention-links" aria-label="Notification Hub"><a href={url + '/asks'} target="_blank" rel="noreferrer"><Inbox />All requests<ExternalLink /></a><a href={url + '/history'} target="_blank" rel="noreferrer"><History />Decision history<ExternalLink /></a><small>Links open in a new tab.</small></nav>}
  </section>
}
