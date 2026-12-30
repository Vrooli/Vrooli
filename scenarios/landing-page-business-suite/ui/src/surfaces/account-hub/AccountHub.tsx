import { useEffect, useState } from 'react';
import { Link, Navigate, useNavigate, useSearchParams } from 'react-router-dom';
import { useUserAuth } from '../../app/providers/useUserAuth';
import { accountFor, householdApp, householdName } from '../../shared/lib/household';
import { getEntitlements } from '../../shared/api/account';
import { createBillingPortalSession } from '../../shared/api/billing';
import type { EntitlementPayload, LandingConfigResponse } from '../../shared/api/types';
import { decodeProductPresentation } from '../public-landing/presentation/decode';
import type { Spotlight } from '../public-landing/presentation/types';
import { nightApp } from '../public-landing/night/apps';
import { loadFrontPage } from '../public-landing/site/siteBrandingSource';
import { SiteShell } from '../public-landing/site/SiteShell';
import { HouseholdPurchase } from './HouseholdPurchase';
import './account-hub.css';

const copy = {
  title: 'Your account',
  intro: 'Your plan, credits, apps, and security in one place.',
  plan: 'Plan',
  planNone: 'No subscription yet',
  planNoneDetail: 'See which apps and features each subscription covers.',
  planHousehold: 'Household licenses are one-time purchases. No subscription is needed.',
  planError: 'We could not load your plan right now. Try again in a moment.',
  planLoading: 'Checking your plan…',
  seePlans: 'See plans',
  manageBilling: 'Manage billing',
  billingNote: 'View invoices, update your payment method, or cancel your web subscription in Stripe.',
  billingFailed: 'The billing portal could not be opened. If this keeps happening, verify your identity under Security and try again.',
  billingCycle: (day: number) => `Billing cycle starts on day ${String(day)} of each month.`,
  credits: 'Credits',
  creditsName: 'For participating apps',
  creditsDetail: 'Check your balance and see which AI features used credits.',
  creditsImageTools: 'Image Tools does not use Vrooli credits.',
  buyCredits: 'Manage credits',
  apps: 'Your apps',
  explore: 'Explore apps',
  downloadApp: 'Download',
  security: 'Security',
  securityName: 'No password',
  securityDetail: 'Add a passkey, or sign out a device.',
  securityOpen: 'Manage security',
  profile: 'Email',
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
  const [params] = useSearchParams();
  const requested = householdApp(params.get('household'));
  const [attempt, setAttempt] = useState(0);
  const navigate = useNavigate();
  const userID = auth.isAuthenticated ? auth.user?.id : undefined;
  const [planRead, setPlanRead] = useState<PlanRead | null>(null);
  const [portalBusy, setPortalBusy] = useState(false);
  const [message, setMessage] = useState('');
  const [pricing, setPricing] = useState<LandingConfigResponse['pricing']>();
  const [spotlights, setSpotlights] = useState<Spotlight[]>([]);

  // The suite's public app list is the one the front page shows.
  useEffect(() => {
    if (!auth.isAuthenticated) return;
    let live = true;
    void loadFrontPage()
      .then(config => {
        if (!live || !config) return;
        setPricing(config.pricing);
        try { setSpotlights((decodeProductPresentation(config.presentation).spotlights ?? []).filter(app => app.slug && app.detail_route)); } catch { /* apps list stays empty */ }
      });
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
  }, [userID, attempt]);

  if (auth.isSessionLoading) {
    return <SiteShell meta={{ title: copy.title, description: copy.intro, noindex: true }}><p role="status">{copy.loading}</p></SiteShell>;
  }
  if (!auth.isAuthenticated) return <Navigate to={'/auth/login?next=' + encodeURIComponent(accountFor(requested))} replace />;

  const currentPlan = planRead?.userID === userID ? planRead : null;
  const entitlementsState = currentPlan?.status ?? 'loading';
  const entitlements = currentPlan?.status === 'ready' ? currentPlan.entitlements : null;
  const purchases = [...(entitlements?.household_licenses ?? [])].sort((a, b) => Number(b.app_key === requested) - Number(a.app_key === requested));
  const imageTools = requested === 'image-tools' || purchases.some(item => item.app_key === 'image-tools');
  const subscription = entitlements?.subscription;
  const hasPlan = subscription && ['active', 'trialing', 'past_due'].includes(subscription.status);
  // An app subscription and the suite may share a tier. Match the purchased price.
  const price = subscription?.price_id || entitlements?.price_id;
  const matches = price ? [...(pricing?.monthly ?? []), ...(pricing?.yearly ?? [])].filter(plan =>
    plan.stripe_price_id === price && (!subscription?.bundle_key || plan.bundle_key === subscription.bundle_key)
  ) : [];
  const planName = price
    ? (matches.length === 1 && matches[0]?.plan_name?.trim()) || 'Subscription'
    : tierName(subscription?.plan_tier) || 'Subscription';
  const sources = new Set(entitlements?.billing_sources);
  const webBilling = sources.has('stripe');
  const unknownBilling = !sources.size || [...sources].some(source => !['stripe', 'apple', 'google'].includes(source));
  const billingCycleStart = entitlements?.billing_cycle_start ?? 0;
  const includedAppKeys = new Set(entitlements?.app_access?.map(grant => grant.app_key));
  const ownedKeys = new Set([...includedAppKeys, ...purchases.map(item => item.app_key)]);
  const ownedApps = spotlights.filter(app => ownedKeys.has(app.app_key));
  const apps = ownedApps.length ? ownedApps : spotlights;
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

  return <SiteShell meta={{ title: copy.title, description: copy.intro, noindex: true }} width="wide" signedIn>
    <header className="account-head">
      <h1>{copy.title}</h1>
      <button type="button" className="button button-secondary" onClick={() => { void auth.logout().then(() => { navigate('/', { replace: true }); }); }}>{copy.signOut}</button>
    </header>
    {message && <p role="status" className="account-say">{message}</p>}
    <div className="account-grid">
      {requested && !purchases.some(item => item.app_key === requested) && (
        <section className="account-card account-card-big" aria-label="Household license">
          <h2>{householdName(requested)}</h2>
          <p role="status">{entitlementsState === 'loading' ? 'Checking for your license…'
            : entitlementsState === 'error' ? 'We couldn’t check your purchase.'
            : 'No file for this app yet. If you paid recently, check that you used the same email, then try again in a moment.'}</p>
          {entitlementsState !== 'loading' && <div className="account-actions">
            <button type="button" className="button button-primary" onClick={() => { setAttempt(n => n + 1); }}>Check again</button>
            <Link className="button button-secondary" to="/contact">Contact support</Link>
          </div>}
        </section>
      )}
      {purchases.map(({ app_key, status }) => <HouseholdPurchase
        key={`${userID ?? ''}-${app_key}-${status}`} app={app_key} status={status}
        name={spotlights.find(item => item.app_key === app_key)?.name ?? householdName(app_key)}
      />)}
      <section className="account-card account-card-big" aria-labelledby="account-plan-title">
        <h2 id="account-plan-title">{copy.plan}</h2>
        {entitlementsState === 'loading' && <p role="status">{copy.planLoading}</p>}
        {entitlementsState === 'error' && <p role="status">{copy.planError}</p>}
        {entitlementsState === 'ready' && (hasPlan
          ? <>
            <p className="account-value">{planName}
              <span className="account-chip" data-status={subscription.status}>{copy.statuses[subscription.status] ?? subscription.status}</span></p>
            {includedAppNames.length > 0 && <p className="account-fine">Includes {includedAppNames.join(', ')}.</p>}
            {webBilling && sources.size === 1 && billingCycleStart > 0 && <p className="account-fine">{copy.billingCycle(billingCycleStart)}</p>}
            {webBilling && sources.size === 1 && <p className="account-fine">{copy.billingNote}</p>}
            {sources.size > 1 && <p className="account-fine">Each provider bills separately. Manage each subscription where you bought it.</p>}
            {unknownBilling && <p className="account-fine">Check your purchase receipt to find the billing provider.</p>}
            <div className="account-actions">
              {webBilling && <button type="button" className="button button-primary" onClick={() => { void openBillingPortal(); }} disabled={portalBusy}>{sources.size > 1 ? 'Manage Stripe billing' : copy.manageBilling}</button>}
              {sources.has('apple') && <a className="button button-secondary" href="https://support.apple.com/en-us/118428">Apple subscription help</a>}
              {sources.has('google') && <a className="button button-secondary" href="https://play.google.com/store/account/subscriptions">Manage in Google Play</a>}
              <Link className="button button-secondary" to="/#plans">{copy.seePlans}</Link>
            </div>
          </>
          : <>
            <p className="account-value">{copy.planNone}</p>
            <p className="account-fine">{requested || purchases.length ? copy.planHousehold : copy.planNoneDetail}</p>
            <div className="account-actions">
              <Link className="button button-primary" to="/#plans">{copy.seePlans}</Link>
            </div>
          </>)}
      </section>
      <section className="account-card account-card-big" aria-labelledby="account-credits-title">
        <h2 id="account-credits-title">{copy.credits}</h2>
        <p className="account-value">{copy.creditsName}</p>
        <p className="account-fine">{imageTools ? copy.creditsImageTools : copy.creditsDetail}</p>
        <div className="account-actions">
          <Link className="button button-secondary" to="/account/credits">{copy.buyCredits}</Link>
        </div>
      </section>
      <section className="account-card" aria-labelledby="account-apps-title">
        <h2 id="account-apps-title">{ownedApps.length ? copy.apps : copy.explore}</h2>
        <ul className="account-apps">
          {apps.map(app => { const icon = nightApp(app.app_key)?.icon; return <li key={app.app_key}><Link to={app.detail_route}>{icon ? <img src={icon} alt="" width={32} height={32} /> : <span />}{app.name}</Link></li>; })}
        </ul>
        <div className="account-actions"><Link className="button button-secondary" to="/download">{copy.downloadApp}</Link></div>
      </section>
      <section className="account-card" aria-labelledby="account-security-title">
        <h2 id="account-security-title">{copy.security}</h2>
        <p className="account-value">{copy.securityName}</p>
        <p className="account-fine">{copy.securityDetail}</p>
        <div className="account-actions">
          <Link className="button button-secondary" to="/account/security">{copy.securityOpen}</Link>
        </div>
      </section>
      <section className="account-card" aria-labelledby="account-profile-title">
        <h2 id="account-profile-title">{copy.profile}</h2>
        <p className="account-value">{auth.user?.email}</p>
        <p><span className="account-chip" data-status={auth.user?.email_verified ? 'active' : 'inactive'}>{auth.user?.email_verified ? copy.verified : copy.unverified}</span></p>
      </section>
    </div>
  </SiteShell>;
}

export default AccountHub;
