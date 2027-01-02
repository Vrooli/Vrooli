import { useState } from 'react'
import { Link } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { ExternalLink, FolderPlus, Heart, MessagesSquare, Settings } from 'lucide-react'
import { buildApiUrl } from '@vrooli/api-base'
import { PageFrame } from '../PageFrame'
import { useLocalProfile } from '@/components/account/localProfile'
import { LocalAccount } from '@/components/account/LocalAccount'
import { useSupport } from '@/components/account/useSupport'
import { VROOLI_ACCOUNT_URL, VROOLI_PLANS_URL } from '@/lib/vrooliSite'

interface PlanOffer {
  name: string
  tier: string
  kind?: string
  period: 'month' | 'year' | 'one_time'
  cents: number
  currency: string
  monthlyCredits?: number
  creditLabel?: string
  scope?: string
  reviewUrl?: string
  testMode?: boolean
}

interface AccountPlanCatalog {
  plans: PlanOffer[]
  supporterPlans: PlanOffer[]
}

function isPlanOffer(plan: PlanOffer) {
  return typeof plan.name === 'string' && typeof plan.tier === 'string' &&
    Number.isFinite(plan.cents) && typeof plan.currency === 'string'
}

function formatPlanPrice(offer: PlanOffer) {
  try {
    return new Intl.NumberFormat(undefined, { style: 'currency', currency: offer.currency.toUpperCase() }).format(offer.cents / 100)
  } catch {
    return `${(offer.cents / 100).toFixed(2)} ${offer.currency.toUpperCase()}`
  }
}

function planScopeLabel(plan: PlanOffer) {
  return plan.scope === 'app' ? 'Prompt Manager' : plan.scope === 'bundle' ? 'Business suite' : 'Vrooli plan'
}

function AccountPlanOffers() {
  const query = useQuery({
    queryKey: ['account', 'plans'],
    queryFn: async ({ signal }): Promise<AccountPlanCatalog> => {
      const response = await fetch(buildApiUrl('/api/v1/account/plans'), { signal, cache: 'no-store' })
      if (!response.ok) throw new Error('Plans unavailable')
      const data: unknown = await response.json()
      if (!data || typeof data !== 'object' || !Array.isArray((data as { plans?: unknown }).plans)) {
        throw new Error('Invalid plan response')
      }
      const payload = data as { plans: PlanOffer[]; supporterPlans?: PlanOffer[] }
      return {
        plans: payload.plans.filter(isPlanOffer),
        supporterPlans: Array.isArray(payload.supporterPlans) ? payload.supporterPlans.filter(isPlanOffer) : [],
      }
    },
    retry: false,
    staleTime: 60_000,
    refetchOnWindowFocus: false,
  })
  const plans = query.data?.plans ?? []
  const supporterPlans = query.data?.supporterPlans ?? []
  if (!plans.length && !supporterPlans.length) return null
  return (
    <details className="pm-account-plans">
      <summary>Current Vrooli plans ({plans.length}{supporterPlans.length ? ` · ${supporterPlans.length} support ${supporterPlans.length === 1 ? 'option' : 'options'}` : ''})</summary>
      {plans.length > 0 && <ul>
        {plans.map((plan, index) => (
          <li key={`${plan.tier}-${plan.period}-${index}`}>
            <span>
              <strong>{plan.name}</strong>
              <small>
                {planScopeLabel(plan)}
                {' · '}{formatPlanPrice(plan)} / {plan.period === 'year' ? 'year' : 'month'}
                {plan.monthlyCredits && plan.monthlyCredits > 0
                  ? ` · ${Math.round(plan.monthlyCredits).toLocaleString()} ${plan.creditLabel ?? 'credits'} / month`
                  : ''}
              </small>
            </span>
            <a href={plan.reviewUrl || VROOLI_PLANS_URL} target="_blank" rel="noopener noreferrer">
              Review <ExternalLink size={14} aria-hidden="true" />
            </a>
          </li>
        ))}
      </ul>}
      {supporterPlans.length > 0 && (
        <div className="pm-account-supporter-offers" aria-label="Support Vrooli">
          <h3>Support Vrooli</h3>
          <p>Optional, paid once. Support opens the supporter collection as a thank-you and never grants credits or a plan.</p>
          <ul>
            {supporterPlans.map((plan, index) => (
              <li key={`supporter-${plan.tier}-${index}`}>
                <span>
                  <strong>{plan.name}</strong>
                  <small>{planScopeLabel(plan)} · {formatPlanPrice(plan)} one-time</small>
                </span>
                <a href={plan.reviewUrl || VROOLI_PLANS_URL} target="_blank" rel="noopener noreferrer">
                  Support <ExternalLink size={14} aria-hidden="true" />
                </a>
              </li>
            ))}
          </ul>
        </div>
      )}
      {[...plans, ...supporterPlans].some(plan => plan.testMode) && <p className="pm-account-plans-note">Test catalog · no real charges.</p>}
    </details>
  )
}

interface AccountReturn { href: string; label: string }

function readAccountReturn(): AccountReturn | null {
  try {
    const raw = sessionStorage.getItem('prompt-manager.account-return')
    if (!raw) return null
    const parsed: unknown = JSON.parse(raw)
    if (!parsed || typeof parsed !== 'object') return null
    const { href, label } = parsed as Partial<AccountReturn>
    if (typeof href !== 'string' || !/^\/chats(?:\?|$)/.test(href)) return null
    if (typeof label !== 'string' || !label.trim()) return null
    return { href, label: label.trim().slice(0, 80) }
  } catch { return null }
}

export default function AccountPage() {
  const { profile, error } = useLocalProfile()
  const [returnTarget] = useState(readAccountReturn)
  const { supporter } = useSupport()
  const operator = profile?.kind === 'operator'
  const state = error && !profile ? 'Local access needs a check.'
    : !profile ? 'Checking this device…'
      : operator ? 'Verified local operator · local permissions stay unchanged.'
        : 'Local profile · no sign-in is required for local work.'

  return (
    <PageFrame active="account">
      <div className="pm-worlds-page pm-worlds-page-wide">
        <div className="pm-worlds-eyebrow">Worlds / Personal</div>
        <h1>Account</h1>
        <p className="pm-worlds-subtitle">{state}</p>
        <div className="pm-account-layout">
          <div className="pm-account-column">
            <LocalAccount />
            <section className="pm-worlds-card" aria-label="Supporter collection">
              <div className="pm-worlds-row pm-support-row">
                <span className="pm-worlds-row-icon" aria-hidden="true"><Heart size={21} /></span>
                <span className="pm-worlds-row-copy">
                  <strong>Supporter collection</strong>
                  <small>{supporter
                    ? 'Active on this profile. Supporter worlds and extras are unlocked.'
                    : 'Included when you support Vrooli or have a paid plan. Free worlds and your own art stay available.'}</small>
                </span>
                <Link className="pm-worlds-button" data-variant="quiet" to="/world?support=1" style={{ textDecoration: 'none' }}>
                  Open collection
                </Link>
              </div>
            </section>
          </div>
          <div className="pm-account-column">
            <section className="pm-worlds-card pm-account-billing-card" aria-label="Billing and plans">
              <div className="pm-worlds-card-head">
                <div>
                  <h2>Billing and plans</h2>
                  <p>Checkout, plan changes, receipts and cancellation are owned by Vrooli.com. Local work stays free without an account.</p>
                </div>
              </div>
              <AccountPlanOffers />
              <div className="pm-settings-link-list">
                <a className="pm-worlds-row" href={VROOLI_ACCOUNT_URL} target="_blank" rel="noopener noreferrer">
                  <span className="pm-worlds-row-icon" aria-hidden="true"><ExternalLink size={20} /></span>
                  <span className="pm-worlds-row-copy">
                    <strong>Manage billing on Vrooli</strong>
                    <small>Invoices, payment method, cancellation and receipts</small>
                  </span>
                  <ExternalLink size={16} aria-hidden="true" />
                </a>
                <a className="pm-worlds-row" href={VROOLI_PLANS_URL} target="_blank" rel="noopener noreferrer">
                  <span className="pm-worlds-row-icon" aria-hidden="true"><Heart size={20} /></span>
                  <span className="pm-worlds-row-copy">
                    <strong>Compare plans and support development</strong>
                    <small>Subscription tiers, credits and supporter collection</small>
                  </span>
                  <ExternalLink size={16} aria-hidden="true" />
                </a>
              </div>
            </section>
            <div className="pm-settings-links">
              <Link className="pm-worlds-button" data-variant="quiet" to="/settings" style={{ textDecoration: 'none' }}>
                <Settings size={17} />Settings
              </Link>
              <Link className="pm-worlds-button" data-variant="quiet" to="/connect" style={{ textDecoration: 'none' }}>
                <FolderPlus size={17} />Agent sources
              </Link>
              <Link className="pm-worlds-button" data-variant="quiet" to={returnTarget?.href ?? '/chats'} style={{ textDecoration: 'none' }}
                onClick={() => { try { sessionStorage.removeItem('prompt-manager.account-return') } catch { /* ignore */ } }}>
                <MessagesSquare size={17} />{returnTarget ? `Return to ${returnTarget.label}` : 'Return to chats'}
              </Link>
              <Link className="pm-worlds-button" data-variant="quiet" to="/world?support=1" style={{ textDecoration: 'none' }}>
                <Heart size={17} />Support the project
              </Link>
            </div>
          </div>
        </div>
      </div>
    </PageFrame>
  )
}
