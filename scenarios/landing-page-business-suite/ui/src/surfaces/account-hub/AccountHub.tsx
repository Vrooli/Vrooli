import { useEffect, useState } from 'react';
import { Link, Navigate, useNavigate } from 'react-router-dom';
import { useUserAuth } from '../../app/providers/useUserAuth';
import { getEntitlements } from '../../shared/api/account';
import { createBillingPortalSession } from '../../shared/api/billing';
import { getLandingConfig } from '../../shared/api/landing';
import type { EntitlementPayload } from '../../shared/api/types';
import { decodeProductPresentation } from '../public-landing/presentation/decode';
import type { Spotlight } from '../public-landing/presentation/types';
import { SiteShell } from '../public-landing/site/SiteShell';
import './account-hub.css';

const copy = {
  title: 'Your account',
  eyebrow: 'Account',
  intro: 'Your plan, credits, apps, and security in one place.',
  plan: 'Plan',
  planNone: 'No subscription yet',
  planNoneDetail: 'See current subscription options for desktop and web.',
  planError: 'We could not load your plan right now. Try again in a moment.',
  planLoading: 'Checking your plan…',
  seePlans: 'See plans',
  manageBilling: 'Manage billing',
  billingNote: 'View invoices, update your payment method, or cancel your web subscription in Stripe.',
  billingFailed: 'The billing portal could not be opened. If this keeps happening, verify your identity under Security and try again.',
  billingCycle: (day: number) => `Billing cycle starts on day ${String(day)} of each month.`,
  credits: 'Credits',
  creditsDetail: 'Review available credits, holds, and usage across the suite.',
  buyCredits: 'Manage credits',
  apps: 'Your apps',
  appsDetail: 'Explore apps in the suite.',
  openApp: 'View',
  downloadApp: 'Download',
  security: 'Security',
  securityDetail: 'Review signed-in devices, add passkeys, and sign out other sessions.',
  securityOpen: 'Manage security',
  profile: 'Profile',
  signedInAs: 'Signed in as',
  verified: 'Verified',
  unverified: 'Unverified',
  signOut: 'Sign out',
  loading: 'Loading your account…',
  statuses: { active: 'Active', trialing: 'Trial', past_due: 'Past due', canceled: 'Canceled', inactive: 'Inactive' } as Record<string, string>,
};

function tierName(tier?: string): string {
  if (!tier) return '';
  return tier.charAt(0).toUpperCase() + tier.slice(1);
}

type PlanRead = { userID: string } & (
  | { status: 'ready'; entitlements: EntitlementPayload }
  | { status: 'loading' | 'error' }
);

export function AccountHub() {
  const auth = useUserAuth();
  const navigate = useNavigate();
  const userID = auth.isAuthenticated ? auth.user?.id : undefined;
  const [planRead, setPlanRead] = useState<PlanRead | null>(null);
  const [portalBusy, setPortalBusy] = useState(false);
  const [message, setMessage] = useState('');
  const [spotlights, setSpotlights] = useState<Spotlight[]>([]);

  // The suite's public app list comes from the homepage document, read
  // without a visitor identity: account views never join experiments.
  useEffect(() => {
    if (!auth.isAuthenticated) return;
    let live = true;
    getLandingConfig(undefined, undefined, { route: '/' })
      .then(config => {
        if (!live) return;
        try { setSpotlights((decodeProductPresentation(config.presentation).spotlights ?? []).filter(app => app.slug && app.detail_route)); } catch { /* apps list stays empty */ }
      })
      .catch(() => undefined);
    return () => { live = false; };
  }, [auth.isAuthenticated]);

  useEffect(() => {
    if (!userID) return;
    let live = true;
    setPlanRead({ userID, status: 'loading' });
    getEntitlements()
      .then(entitlements => { if (live) setPlanRead({ userID, status: 'ready', entitlements }); })
      .catch(() => { if (live) setPlanRead({ userID, status: 'error' }); });
    return () => { live = false; };
  }, [userID]);

  if (auth.isSessionLoading) {
    return <SiteShell meta={{ title: copy.title, description: copy.intro, noindex: true }}><p role="status">{copy.loading}</p></SiteShell>;
  }
  if (!auth.isAuthenticated) return <Navigate to="/auth/login?next=%2Faccount" replace />;

  const currentPlan = planRead?.userID === userID ? planRead : null;
  const entitlementsState = currentPlan?.status ?? 'loading';
  const entitlements = currentPlan?.status === 'ready' ? currentPlan.entitlements : null;
  const subscription = entitlements?.subscription;
  const hasPlan = subscription && ['active', 'trialing', 'past_due'].includes(subscription.status);
  const sources = new Set(entitlements?.billing_sources);
  const webBilling = sources.has('stripe');
  const unknownBilling = !sources.size || [...sources].some(source => !['stripe', 'apple', 'google'].includes(source));
  const billingCycleStart = entitlements?.billing_cycle_start ?? 0;
  const includedAppKeys = new Set(entitlements?.app_access?.map(grant => grant.app_key));
  const includedAppNames = Array.from(includedAppKeys, key => (
    spotlights.find(app => app.app_key === key)?.name ?? key.split('-').map(tierName).join(' ')
  ));

  const openBillingPortal = async () => {
    setPortalBusy(true); setMessage('');
    try {
      const portal = await createBillingPortalSession(window.location.href);
      if (!portal.url) throw new Error('missing portal url');
      window.location.href = portal.url;
    } catch {
      setMessage(copy.billingFailed);
      setPortalBusy(false);
    }
  };

  return <SiteShell meta={{ title: copy.title, description: copy.intro, noindex: true }} width="wide">
    <header className="account-hub-header">
      <p className="account-hub-eyebrow">{copy.eyebrow}</p>
      <h1>{copy.title}</h1>
      <p className="account-hub-intro">{copy.intro}</p>
      {message && <p role="status" className="account-hub-status">{message}</p>}
    </header>
    <div className="account-hub-grid">
      <section className="account-card" aria-labelledby="account-plan-title">
        <h2 id="account-plan-title">{copy.plan}</h2>
        {entitlementsState === 'loading' && <p role="status">{copy.planLoading}</p>}
        {entitlementsState === 'error' && <p role="status">{copy.planError}</p>}
        {entitlementsState === 'ready' && (hasPlan
          ? <>
            <p className="account-plan-name">{tierName(subscription.plan_tier) || 'Subscription'}
              <span className="account-chip" data-status={subscription.status}>{copy.statuses[subscription.status] ?? subscription.status}</span></p>
            {includedAppNames.length > 0 && <p className="account-fine">Includes {includedAppNames.join(', ')}.</p>}
            {webBilling && sources.size === 1 && billingCycleStart > 0 && <p className="account-fine">{copy.billingCycle(billingCycleStart)}</p>}
            {webBilling && sources.size === 1 && <p className="account-fine">{copy.billingNote}</p>}
            {sources.size > 1 && <p className="account-fine">Each provider bills separately. Manage each subscription where you bought it.</p>}
            {unknownBilling && <p className="account-fine">Check your purchase receipt to find the billing provider.</p>}
            <div className="account-card-actions">
              {webBilling && <button type="button" className="button button-primary" onClick={() => { void openBillingPortal(); }} disabled={portalBusy}>{sources.size > 1 ? 'Manage Stripe billing' : copy.manageBilling}</button>}
              {sources.has('apple') && <a className="button button-secondary" href="https://support.apple.com/en-us/118428">Apple subscription help</a>}
              {sources.has('google') && <a className="button button-secondary" href="https://play.google.com/store/account/subscriptions">Manage in Google Play</a>}
              <Link className="button button-secondary" to="/#plans">{copy.seePlans}</Link>
            </div>
          </>
          : <>
            <p className="account-plan-name">{copy.planNone}</p>
            <p className="account-fine">{copy.planNoneDetail}</p>
            <div className="account-card-actions">
              <Link className="button button-primary" to="/#plans">{copy.seePlans}</Link>
            </div>
          </>)}
      </section>
      <section className="account-card" aria-labelledby="account-credits-title">
        <h2 id="account-credits-title">{copy.credits}</h2>
        <p className="account-fine">{copy.creditsDetail}</p>
        <div className="account-card-actions">
          <Link className="button button-secondary" to="/account/credits">{copy.buyCredits}</Link>
        </div>
      </section>
      <section className="account-card account-card-apps" aria-labelledby="account-apps-title">
        <h2 id="account-apps-title">{copy.apps}</h2>
        <p className="account-fine">{copy.appsDetail}</p>
        <ul className="account-app-list">
          {spotlights.map(app => <li key={app.app_key}>
            <div className="account-app-copy"><b>{app.name}</b>{app.tagline && <span>{app.tagline}</span>}</div>
            <div className="account-app-actions">
              <Link className="button button-quiet" to={app.detail_route}>{copy.openApp}</Link>
              <Link className="button button-secondary" to={`${app.detail_route}/download`}>{copy.downloadApp}</Link>
            </div>
          </li>)}
        </ul>
      </section>
      <section className="account-card" aria-labelledby="account-security-title">
        <h2 id="account-security-title">{copy.security}</h2>
        <p className="account-fine">{copy.securityDetail}</p>
        <div className="account-card-actions">
          <Link className="button button-secondary" to="/account/security">{copy.securityOpen}</Link>
        </div>
      </section>
      <section className="account-card" aria-labelledby="account-profile-title">
        <h2 id="account-profile-title">{copy.profile}</h2>
        <p className="account-fine">{copy.signedInAs}</p>
        <p className="account-profile-email">{auth.user?.email}
          <span className="account-chip" data-status={auth.user?.email_verified ? 'active' : 'inactive'}>{auth.user?.email_verified ? copy.verified : copy.unverified}</span></p>
        <div className="account-card-actions">
          <button type="button" className="button button-quiet" onClick={() => { void auth.logout().then(() => { navigate('/', { replace: true }); }); }}>{copy.signOut}</button>
        </div>
      </section>
    </div>
  </SiteShell>;
}

export default AccountHub;
