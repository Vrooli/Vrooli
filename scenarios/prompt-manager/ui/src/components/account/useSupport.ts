import { useQuery, useQueryClient } from '@tanstack/react-query'
import { buildApiUrl } from '@vrooli/api-base'

export interface SupportView {
  supporter: boolean
  through: '' | 'support' | 'plan'
  signedIn: boolean
  /** Where this computer is signed in, when it is not. */
  signInUrl?: string
}

// Before the shared record, this browser kept its own answer. Whoever holds it
// keeps their things until the website has answered for this computer's
// account; then the entry goes and the shared record alone decides.
const BROWSER_GRANT = 'prompt-manager.supporter-grant.v1'
const QUERY_KEY = ['account', 'support']

function hasBrowserGrant() {
  try { return localStorage.getItem(BROWSER_GRANT) !== null } catch { return false }
}

function isSupportView(view: unknown): view is SupportView {
  if (!view || typeof view !== 'object' ||
    !('supporter' in view) || typeof view.supporter !== 'boolean' ||
    !('signedIn' in view) || typeof view.signedIn !== 'boolean' ||
    !('through' in view)) return false
  if ('signInUrl' in view && typeof view.signInUrl !== 'string') return false
  return view.supporter ? view.through === 'support' || view.through === 'plan' : view.through === ''
}

async function ask(refresh: boolean): Promise<SupportView> {
  const response = await fetch(buildApiUrl(refresh ? '/api/v1/account/support/refresh' : '/api/v1/account/support'), {
    method: refresh ? 'POST' : 'GET', cache: 'no-store',
  })
  if (!response.ok) throw new Error('Support status unavailable')
  const view: unknown = await response.json()
  if (!isSupportView(view)) throw new Error('Support status unavailable')
  if (refresh && view.signedIn) {
    try { localStorage.removeItem(BROWSER_GRANT) } catch { /* It is asked again next time. */ }
    // The shared answer wins even if the browser prevented cleanup.
    return view
  }
  return view.supporter || !hasBrowserGrant() ? view : { ...view, supporter: true, through: 'support' }
}

async function load() {
  if (hasBrowserGrant()) {
    try { return await ask(true) } catch { /* Cable out: the kept record answers. */ }
  }
  return ask(false)
}

/** Whether this person supports Vrooli, as every app on this computer reads it. */
export function useSupport() {
  const client = useQueryClient()
  // Another app can confirm a payment or refund while this page is hidden.
  const query = useQuery({ queryKey: QUERY_KEY, queryFn: load, retry: false, staleTime: 5 * 60_000, refetchOnWindowFocus: 'always' })
  const check = async () => {
    const view = await ask(true)
    await client.cancelQueries({ queryKey: QUERY_KEY })
    client.setQueryData(QUERY_KEY, view)
    return view
  }
  return { supporter: query.data?.supporter ?? false, signInUrl: query.data?.signInUrl, check }
}
