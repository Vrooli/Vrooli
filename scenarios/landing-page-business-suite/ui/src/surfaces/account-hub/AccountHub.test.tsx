import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, screen, waitFor } from '@testing-library/react';
import { renderWithProviders as render } from '@vrooli/api-base/testing';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { AccountHub } from './AccountHub';
import { publicConfig } from '../public-landing/presentation/publicTestFixtures';
import { LandingVariantContext, type LandingVariantContextType } from '../../app/providers/LandingVariantContext';
import { UserAuthContext, type UserAuthContextValue } from '../../app/providers/UserAuthContext';

const mocks = vi.hoisted(() => ({
  getHouseholdLicense: vi.fn<typeof import('../../shared/api/account').getHouseholdLicense>(),
  getEntitlements: vi.fn<typeof import('../../shared/api/account').getEntitlements>(),
  portal: vi.fn<typeof import('../../shared/api/billing').createBillingPortalSession>(),
}));
vi.mock('../../shared/api/account', () => ({ getEntitlements: mocks.getEntitlements, getHouseholdLicense: mocks.getHouseholdLicense }));
vi.mock('../../shared/api/landing', () => ({ getLandingConfig: vi.fn(() => Promise.resolve(publicConfig('/'))) }));
vi.mock('../../shared/api/billing', () => ({ createBillingPortalSession: mocks.portal }));
vi.mock('../public-landing/site/useSiteIdentity', () => ({
  useSiteIdentity: () => ({ brandName: 'Configured suite', brandLogo: '', tagline: '', contactEmail: '', addressLines: [], copyright: '© Configured', businessName: '', headerAction: undefined }),
}));
vi.unmock('../../app/providers/useLandingVariant');
vi.unmock('../../app/providers/useUserAuth');

const user = { id: 'user-1', email: 'customer@example.test', email_verified: true };
const auth: UserAuthContextValue = { user, isAuthenticated: true, isSessionLoading: false, logout: vi.fn().mockResolvedValue(undefined), refreshSession: vi.fn().mockResolvedValue(undefined) };

function accountHubTree(session: UserAuthContextValue, route = '/account') {
  const config = publicConfig('/');
  const value: LandingVariantContextType = { config, variant: { slug: 'control' }, loading: false, error: null, resolution: 'api_select', statusNote: null, lastUpdated: null, refresh: vi.fn(), request: { route: '/', locale: '', variant: '' } };
  return (
    <MemoryRouter initialEntries={[route]}>
      <LandingVariantContext.Provider value={value}>
        <UserAuthContext.Provider value={session}>
          <Routes>
            <Route path="/account" element={<AccountHub />} />
            <Route path="/auth/login" element={<p>Configured sign-in page</p>} />
          </Routes>
        </UserAuthContext.Provider>
      </LandingVariantContext.Provider>
    </MemoryRouter>
  );
}

function mount(session = auth) {
  return render(accountHubTree(session), { withoutRouter: true });
}

beforeEach(() => {
  mocks.getEntitlements.mockReset();
  mocks.portal.mockReset();
  mocks.getEntitlements.mockResolvedValue({ billing_sources: ['stripe'], status: 'active', plan_tier: 'pro', features: [], subscription: { status: 'active', plan_tier: 'pro' } });
});
afterEach(() => { cleanup(); vi.restoreAllMocks(); });

describe('account hub', () => {
  it('lets a buyer recheck a delayed household purchase before considering another payment', async () => {
    mocks.getEntitlements.mockResolvedValueOnce({ status: 'inactive', features: [] })
      .mockResolvedValueOnce({ status: 'inactive', features: [], household_licenses: [
        { app_key: 'image-tools', bundle_key: 'business_suite', status: 'active' },
      ] });
    render(accountHubTree(auth, '/account?household=image-tools'), { withoutRouter: true });
    expect(screen.getByText('Image Tools does not use Vrooli credits.')).toBeVisible();
    fireEvent.click(await screen.findByRole('button', { name: 'Check again' }));
    expect(await screen.findByRole('button', { name: 'Save license' })).toBeVisible();
    expect(screen.getByText('Image Tools does not use Vrooli credits.')).toBeVisible();
    expect(screen.getByText(/Household licenses are one-time purchases/)).toBeVisible();
    expect(screen.queryByText(/still checking/)).toBeNull();
  });

  it('downloads a household receipt and keeps refund requests separate from billing', async () => {
    mocks.getEntitlements.mockResolvedValue({ status: 'inactive', features: [], household_licenses: [
      { app_key: 'image-tools', bundle_key: 'business_suite', status: 'active' },
    ] });
    mocks.getHouseholdLicense.mockResolvedValue({ token: 'signed-example', status: 'active' });
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});
    mount();
    fireEvent.click(await screen.findByRole('button', { name: 'Save license' }));
    await waitFor(() => { expect(click).toHaveBeenCalled(); });
    expect(mocks.getHouseholdLicense).toHaveBeenCalledWith('image-tools');
    expect(screen.getByText('Image Tools does not use Vrooli credits.')).toBeVisible();
    expect(screen.getByRole('link', { name: 'Request a refund' })).toHaveAttribute('href', '/contact?topic=refund');
    expect(mocks.portal).not.toHaveBeenCalled();
  });

  it('does not present a shared tier as a purchase when the price is absent from the catalog', async () => {
    mocks.getEntitlements.mockResolvedValue({ status: 'active', subscription: { status: 'active', plan_tier: 'solo', price_id: 'unknown' } });
    mount();
    expect(await screen.findByText('Subscription')).toBeVisible();
    expect(screen.queryByText('Solo')).toBeNull();
    expect(screen.getByRole('heading', { name: 'Explore apps' })).toBeVisible();
  });

  it('shows the plan, credit management, billing entry, security and profile for a subscriber', async () => {
    mount();
    expect(await screen.findByText('Pro')).toBeInTheDocument();
    expect(screen.getByText('Active')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Manage credits' })).toHaveAttribute('href', '/account/credits');
    expect(screen.getByText(/participating apps/)).toBeVisible();
    expect(screen.queryByText(/every app|never expire|Image Tools/)).toBeNull();
    expect(screen.getByRole('button', { name: 'Manage billing' })).toBeEnabled();
    expect(screen.getByRole('link', { name: 'Manage security' })).toHaveAttribute('href', '/account/security');
    expect(screen.getByText(user.email)).toBeInTheDocument();
    expect(screen.getByText('Verified')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Sign out' })).toBeEnabled();
  });
  it.each([['apple'], ['google'], ['unknown'], [undefined]])('does not send %s customers to Stripe', async source => {
    mocks.getEntitlements.mockResolvedValue({ billing_sources: source ? [source] : [], status: 'active', features: [], subscription: { status: 'active', plan_tier: 'pro' } });
    mount();
    await screen.findByText('Pro');
    expect(screen.queryByRole('button', { name: /Manage.*billing/ })).toBeNull();
    expect(screen.queryByText(/Stripe/)).toBeNull();
    if (source === 'apple') expect(screen.getByRole('link', { name: 'Apple subscription help' })).toHaveAttribute('href', 'https://support.apple.com/en-us/118428');
    else if (source === 'google') expect(screen.getByRole('link', { name: 'Manage in Google Play' })).toHaveAttribute('href', 'https://play.google.com/store/account/subscriptions');
    else expect(screen.getByText(/Check your purchase receipt/)).toBeVisible();
  });

  it('separates concurrent store and website subscriptions', async () => {
    mocks.getEntitlements.mockResolvedValue({ billing_sources: ['stripe', 'google'], status: 'active', features: [], subscription: { status: 'active' } });
    mount();
    expect(await screen.findByText(/Each provider bills separately/)).toBeVisible();
    expect(screen.getByRole('button', { name: 'Manage Stripe billing' })).toBeEnabled();
    expect(screen.getByRole('link', { name: 'Manage in Google Play' })).toBeVisible();
  });

  it('invites a visitor without a subscription to see plans instead of inventing one', async () => {
    mocks.getEntitlements.mockResolvedValue({ status: 'inactive', features: [], subscription: { status: 'inactive' } });
    mount();
    expect(await screen.findByText('No subscription yet')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Manage billing' })).not.toBeInTheDocument();
    expect(screen.getAllByRole('link', { name: /plans|credits/i }).length).toBeGreaterThan(0);
  });
  it('shows the effective app scope instead of promising access to the whole suite', async () => {
    mocks.getEntitlements.mockResolvedValue({
      status: 'active', plan_tier: 'pro', features: [], subscription: { status: 'active', plan_tier: 'pro' },
      app_access: [{ app_key: 'audio-tools', bundle_key: 'business_suite', status: 'active' }],
    });
    mount();
    expect(await screen.findByText('Includes Audio Tools.')).toBeVisible();
    expect(screen.queryByText(/every suite app is included/i)).not.toBeInTheDocument();
  });
  it('hides a previous user’s plan as soon as a different account owns the session', async () => {
    mocks.getEntitlements.mockResolvedValueOnce({
      status: 'active', plan_tier: 'pro', features: [], subscription: { status: 'active', plan_tier: 'pro' },
      app_access: [{ app_key: 'audio-tools', bundle_key: 'business_suite', status: 'active' }],
    });
    type Snapshot = Awaited<ReturnType<typeof mocks.getEntitlements>>;
    let finishRead!: (snapshot: Snapshot) => void;
    mocks.getEntitlements.mockImplementationOnce(() => new Promise((resolve) => { finishRead = resolve; }));
    const view = mount();
    expect(await screen.findByText('Includes Audio Tools.')).toBeVisible();

    const alternate = { ...user, id: 'user-2', email: 'alternate@example.test' };
    view.rerender(accountHubTree({ ...auth, user: alternate }));
    expect(screen.getByText(alternate.email)).toBeVisible();
    expect(screen.queryByText('Includes Audio Tools.')).toBeNull();
    expect(screen.getByText('Checking your plan…')).toBeVisible();

    finishRead({ status: 'inactive', features: [], subscription: { status: 'inactive' } });
    expect(await screen.findByText('No subscription yet')).toBeVisible();
  });
  it('reports an entitlement outage without breaking the page', async () => {
    mocks.getEntitlements.mockRejectedValue(new Error('offline'));
    mount();
    await waitFor(() => { expect(screen.getAllByText('We could not load your plan right now. Try again in a moment.').length).toBeGreaterThan(0); });
    expect(screen.getByRole('button', { name: 'Sign out' })).toBeEnabled();
  });
  it('sends an anonymous visitor to sign in with a return path to the hub', () => {
    mount({ ...auth, user: null, isAuthenticated: false });
    expect(screen.getByText('Configured sign-in page')).toBeInTheDocument();
  });
});
