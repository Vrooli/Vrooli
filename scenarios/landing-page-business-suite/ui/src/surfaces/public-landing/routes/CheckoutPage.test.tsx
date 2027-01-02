import { describe, expect, it, vi, beforeEach } from 'vitest';
import { fireEvent, screen, waitFor } from '@testing-library/react';
import { Code, ConnectError } from '@connectrpc/connect';
import { renderWithProviders } from "@vrooli/api-base/testing";
import { listBusinessAccounts } from '../../../shared/api/auth';
vi.mock('../../../shared/api/auth', async importOriginal => ({
  ...await importOriginal<typeof import('../../../shared/api/auth')>(), listBusinessAccounts: vi.fn(),
}));
const auth = vi.hoisted(() => ({ isAuthenticated: false }));
vi.mock('../../../app/providers/useUserAuth', () => ({ useUserAuth: () => auth }));
import { CheckoutPage } from './CheckoutPage';
import * as api from '../../../shared/api';
import type { PricingOverview } from '../../../shared/api';
import { ApiError } from '../../../shared/api/common';

vi.mock('../../../shared/api', async () => {
  const actual = await vi.importActual<typeof import('../../../shared/api')>('../../../shared/api');
  return {
    ...actual,
    getPlans: vi.fn(),
    createCheckoutSession: vi.fn(),
  };
});

const getPlans = vi.mocked(api.getPlans);
const createCheckoutSession = vi.mocked(api.createCheckoutSession);

const pricing: PricingOverview = {
  bundle: {
    bundle_key: 'business-suite',
    name: 'Business Suite',
    stripe_product_id: 'prod_test',
    credits_per_usd: 1,
    display_credits_multiplier: 1,
    display_credits_label: 'credits',
    environment: 'test',
  },
  monthly: [
    {
      plan_name: 'Solo Monthly',
      plan_tier: 'solo',
      billing_interval: 'month',
      amount_cents: 3900,
      currency: 'usd',
      intro_enabled: false,
      stripe_price_id: 'price_solo',
      monthly_included_credits: 100,
      one_time_bonus_credits: 0,
      plan_rank: 1,
      bonus_type: 'none',
      display_enabled: true,
      display_weight: 1,
      metadata: { features: ['Fast setup'] },
    },
    {
      plan_name: 'Pro Monthly',
      plan_tier: 'pro',
      billing_interval: 'month',
      amount_cents: 9900,
      currency: 'usd',
      intro_enabled: false,
      stripe_price_id: 'price_pro',
      monthly_included_credits: 500,
      one_time_bonus_credits: 0,
      plan_rank: 2,
      bonus_type: 'none',
      display_enabled: true,
      display_weight: 1,
      metadata: {},
    },
  ],
  yearly: [],
  updated_at: '2026-01-01T00:00:00Z',
};

function renderCheckout(path = '/checkout?price_id=price_solo') {
  return renderWithProviders(<CheckoutPage />, { route: path });
}

describe('CheckoutPage', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    auth.isAuthenticated = false;
    getPlans.mockResolvedValue(pricing);
    createCheckoutSession.mockImplementation(() => new Promise(() => undefined));
  });

  it('reviews monthly credits and binds the selected wallet before contacting Stripe', async () => {
    getPlans.mockResolvedValue({ ...pricing, bundle: { ...pricing.bundle, metadata: { subscription_credits: true } } });
    auth.isAuthenticated = true;
    vi.mocked(listBusinessAccounts).mockResolvedValue([{ id: 'acct_test', display_name: 'Studio', role: 'owner' }]);
    renderCheckout();
    const confirm = await screen.findByRole('button', { name: 'Continue to Stripe for Studio' });
    for (const link of screen.getAllByRole('link', { name: 'Account' })) {
      expect(link).toHaveAttribute('href', '/account');
    }
    expect(screen.queryByRole('link', { name: 'Sign in' })).toBeNull();
    expect(screen.getByText(/100 credits with each monthly payment/)).toBeVisible();
    expect(createCheckoutSession).not.toHaveBeenCalled();
    fireEvent.click(confirm);
    await waitFor(() => { expect(createCheckoutSession).toHaveBeenCalledWith(expect.objectContaining({
      business_account_id: 'acct_test', price_id: 'price_solo',
    })); });
  });

  it.each(['Orion Workspace', ''])('uses commerce-owned bundle identity in terms, or generic copy when absent: %s', name => {
    getPlans.mockResolvedValue({ ...pricing, bundle: { ...pricing.bundle, name } });
    renderCheckout();
    return waitFor(() => {
      expect(screen.getByText((_, element) => element?.classList.contains('site-checkout-fine') === true && element.textContent === `By continuing you agree to the terms and acknowledge this subscription is for ${name || 'the selected plan'}. See our privacy policy.`)).toBeVisible();
      expect(screen.queryByText(/Aquila/)).toBeNull();
      expect(createCheckoutSession).toHaveBeenCalledWith(expect.objectContaining({ price_id: 'price_solo' }));
    });
  });

  it('selects the requested displayed plan and starts a Stripe checkout session', async () => {
    renderCheckout();

    expect(await screen.findByRole('heading', { name: 'Solo Monthly', level: 2 })).toBeInTheDocument();
    await waitFor(() => {
      expect(createCheckoutSession).toHaveBeenCalledWith(expect.objectContaining({
        price_id: 'price_solo',
      }));
    });
  });

  it('reviews a household offer before creating a session and comes back to the license flow', async () => {
    getPlans.mockResolvedValue({ ...pricing, household_licenses: [{
      ...pricing.monthly[0]!, plan_name: 'Photo household', bundle_key: pricing.bundle.bundle_key, plan_tier: 'household', kind: 'household_license',
      billing_interval: 'one_time', amount_cents: 7900, stripe_price_id: 'price_home', monthly_included_credits: 0,
      metadata: { app_entitlements: { 'image-tools': { features: ['batch'] } } },
    }] });
    renderCheckout('/checkout?price_id=price_home&household_app=image-tools&feature=batch');
    const confirm = await screen.findByRole('button', { name: /Continue to Stripe/ });
    expect(screen.getByText('$79.00')).toBeVisible();
    expect(screen.getByText(/Stripe test mode · Image Tools/)).toBeVisible();
    expect(createCheckoutSession).not.toHaveBeenCalled();
    fireEvent.click(confirm);
    await waitFor(() => { expect(createCheckoutSession).toHaveBeenCalledWith(expect.objectContaining({
      price_id: 'price_home', household: true,
      success_url: window.location.origin + '/thank-you?type=household&app=image-tools&session_id={CHECKOUT_SESSION_ID}',
      cancel_url: window.location.origin + '/checkout?price_id=price_home&household_app=image-tools&feature=batch&cancelled=1',
    })); });
    expect(screen.getByText(/year of updates/)).toBeVisible();
    expect(screen.getByText(/one-time purchase with no automatic renewal/)).toBeVisible();
    expect(screen.queryByText(/subscription is for/)).toBeNull();
  });

  it.each(['price_solo', 'price_home'])('refuses a changed household offer instead of sending the buyer to %s', async price => {
    getPlans.mockResolvedValue({ ...pricing, household_licenses: [{
      ...pricing.monthly[0]!, plan_name: 'Different app', bundle_key: pricing.bundle.bundle_key, plan_tier: 'household', kind: 'household_license',
      billing_interval: 'one_time', amount_cents: 7900, stripe_price_id: 'price_home', monthly_included_credits: 0,
      metadata: { app_entitlements: { 'another-app': { features: ['batch'] } } },
    }] });
    renderCheckout('/checkout?price_id=' + price + '&household_app=image-tools&feature=batch');
    expect(await screen.findByRole('heading', { name: 'Plan unavailable' })).toBeVisible();
    expect(createCheckoutSession).not.toHaveBeenCalled();
  });

  it('keeps a cancelled household checkout in review and catches a changed payment total', async () => {
    getPlans.mockResolvedValue({ ...pricing, household_licenses: [{
      ...pricing.monthly[0]!, plan_name: 'Photo household', bundle_key: pricing.bundle.bundle_key, plan_tier: 'household', kind: 'household_license',
      billing_interval: 'one_time', amount_cents: 7900, stripe_price_id: 'price_home', monthly_included_credits: 0,
      metadata: { app_entitlements: { 'image-tools': { features: ['batch'] } } },
    }] });
    createCheckoutSession.mockResolvedValue({ url: 'https://checkout.example.test/', session_id: 'cs_fake', stripe_price_id: 'price_home',
      amount_cents: 8200, currency: 'usd', session_kind: 'household_license' });
    renderCheckout('/checkout?price_id=price_home&household_app=image-tools&feature=batch&cancelled=1');
    expect(await screen.findByText('Checkout cancelled')).toBeVisible();
    expect(createCheckoutSession).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: /Continue to Stripe/ }));
    expect(await screen.findByText(/offer changed/)).toBeVisible();
    expect(createCheckoutSession).toHaveBeenCalledTimes(1);
  });

  it('takes a support payment as a one-time payment, not a subscription', async () => {
    getPlans.mockResolvedValue({ ...pricing, supporter_contributions: [{
      ...pricing.monthly[0]!, plan_name: 'Support Vrooli', plan_tier: 'donation', kind: 'supporter_contribution',
      billing_interval: 'one_time', amount_cents: 500, stripe_price_id: 'price_support', monthly_included_credits: 0, metadata: {},
    }] });
    renderCheckout('/checkout?price_id=price_support');
    await waitFor(() => { expect(createCheckoutSession).toHaveBeenCalledWith(expect.objectContaining({ price_id: 'price_support' })); });
    expect(screen.getByText(/one-time payment that supports Vrooli/)).toBeVisible();
    expect(screen.queryByText(/subscription is for/)).toBeNull();
  });

  it('shows the scoped offer name and amount before signing the checkout terms', async () => {
    getPlans.mockResolvedValue({ ...pricing, monthly: [{
      ...pricing.monthly[0]!, plan_name: 'Audio Tools', amount_cents: 1055, stripe_price_id: 'price_audio',
      metadata: { app_entitlements: { 'audio-tools': { features: ['transcribe'] } } },
    }] });
    renderCheckout('/checkout?price_id=price_audio&business_account_id=personal-test');
    expect(await screen.findByRole('heading', { name: 'Audio Tools', level: 2 })).toBeVisible();
    expect(screen.getByText('$10.55 / month')).toBeVisible();
    expect(screen.getByText(/this subscription is for Audio Tools/)).toBeVisible();
    expect(createCheckoutSession).toHaveBeenCalledWith(expect.objectContaining({ price_id: 'price_audio', business_account_id: 'personal-test' }));
  });

  it.each([Code.PermissionDenied, Code.Unauthenticated])('directs an unavailable checkout account to sign-in (%s)', async code => {
    createCheckoutSession.mockRejectedValue(new ConnectError('owner denial', code));
    renderCheckout('/checkout?price_id=price_solo&business_account_id=personal-test');

    expect(await screen.findByText('Sign in to the account selected for this checkout.')).toBeVisible();
    expect(screen.getByRole('link', { name: 'View your account' })).toHaveAttribute('href', '/account');
    expect(screen.queryByRole('button', { name: 'Retry checkout' })).toBeNull();
  });

  it('shows a retryable load error when the plan catalog cannot be fetched', async () => {
    getPlans.mockRejectedValue(new Error('Catalog unavailable'));
    renderCheckout();

    expect(await screen.findByText('Unable to load checkout')).toBeInTheDocument();
    expect(screen.getByText('Something went wrong. Please try again.')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument();
  });

  it('uses the generic message for an unknown catalog failure', async () => {
    getPlans.mockRejectedValue('catalog unavailable');
    renderCheckout();

    expect(await screen.findByText('Something went wrong. Please try again.')).toBeInTheDocument();
  });

  it('ignores a catalog response that settles after the page unmounts', async () => {
    let resolvePlans!: (value: PricingOverview) => void;
    getPlans.mockReturnValue(new Promise((resolve) => { resolvePlans = resolve; }));
    const view = renderCheckout();
    view.unmount();
    resolvePlans(pricing);
    await Promise.resolve();

    expect(createCheckoutSession).not.toHaveBeenCalled();
  });

  it('ignores a catalog failure that settles after the page unmounts', async () => {
    let rejectPlans!: (reason?: unknown) => void;
    getPlans.mockReturnValue(new Promise((_resolve, reject) => { rejectPlans = reject; }));
    const view = renderCheckout();
    view.unmount();
    rejectPlans(new Error('late catalog failure'));
    await Promise.resolve();

    expect(createCheckoutSession).not.toHaveBeenCalled();
  });

  it('distinguishes network failures and retries loading the catalog', async () => {
    getPlans
      .mockRejectedValueOnce(new ApiError('Offline', 'network'))
      .mockResolvedValueOnce(pricing);
    renderCheckout();

    expect(await screen.findByRole('heading', { name: 'Connection issue' })).toBeInTheDocument();
    expect(screen.getByText('Unable to connect. Please check your internet connection.')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByRole('heading', { name: 'Solo Monthly', level: 2 })).toBeInTheDocument();
  });

  it.each([
    [new ApiError('Maintenance window', 'server_error'), 'Something went wrong on our end. Please try again later.', true],
    [new ApiError('Slow down', 'rate_limited'), 'Too many requests. Please wait a moment and try again.', true],
    [new ApiError('Invalid plan', 'validation'), 'The request was invalid. Please check your input and try again.', false],
    [new ApiError('Plan removed', 'not_found'), 'The requested resource was not found.', false],
  ])('classifies %s catalog errors with the correct retry affordance', async (error, message, retryable) => {
    getPlans.mockRejectedValue(error);
    renderCheckout();

    expect(await screen.findByText(message)).toBeInTheDocument();
    if (retryable) {
      expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument();
    } else {
      expect(screen.queryByRole('button', { name: 'Try again' })).toBeNull();
    }
  });

  it('explains when no displayed plans can be checked out', async () => {
    getPlans.mockResolvedValue({ ...pricing, monthly: [{ ...pricing.monthly[0]!, display_enabled: false }] });
    renderCheckout();
    expect(await screen.findByRole('heading', { name: 'Plan unavailable' })).toBeInTheDocument();
    expect(createCheckoutSession).not.toHaveBeenCalled();
  });

  // A transport's own words mean nothing to a buyer, and tell them nothing to do.
  it.each([[Code.Unimplemented, 'HTTP 404', 'Payments are temporarily unavailable. Please try again later.'],
    [Code.Internal, 'could not create checkout', 'Payments are temporarily unavailable. Please try again later.'],
    [Code.Unavailable, 'fetch failed', 'Unable to connect. Please check your internet connection.']])('says what to do when checkout cannot start (%s)', async (code, raw, words) => {
    createCheckoutSession.mockRejectedValue(new ConnectError(raw, code));
    renderCheckout('/checkout?price_id=price_solo');

    expect(await screen.findByText(words)).toBeVisible();
    expect(document.body).not.toHaveTextContent(raw);
    expect(screen.getByRole('button', { name: 'Retry checkout' })).toBeEnabled();
  });

  it('surfaces a missing Stripe redirect URL and retries session creation safely', async () => {
    createCheckoutSession.mockResolvedValue({} as Awaited<ReturnType<typeof api.createCheckoutSession>>);
    renderCheckout();

    expect(await screen.findByText('Checkout failed')).toBeInTheDocument();
    expect(screen.getByText('Stripe did not return a checkout URL. Try again or contact support.')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Retry checkout' }));
    await waitFor(() => { expect(createCheckoutSession).toHaveBeenCalledTimes(2); });
  });

  it('does not update checkout state when session creation settles after unmount', async () => {
    let resolveSession!: (value: Awaited<ReturnType<typeof api.createCheckoutSession>>) => void;
    createCheckoutSession.mockReturnValue(new Promise((resolve) => { resolveSession = resolve; }));
    const view = renderCheckout();
    expect(await screen.findByRole('heading', { name: 'Solo Monthly', level: 2 })).toBeInTheDocument();
    await waitFor(() => { expect(createCheckoutSession).toHaveBeenCalledTimes(1); });
    view.unmount();
    resolveSession({ url: 'https://checkout.example.test/session', session_id: 'cs_test_123' });
    await Promise.resolve();
  });

  it('renders selected plan features and refuses an unknown explicit price', async () => {
    getPlans.mockResolvedValue({
      ...pricing,
      monthly: [{ ...pricing.monthly[0]!, metadata: { features: ['Priority support', 42, 'Analytics'] } as unknown as typeof pricing.monthly[number]['metadata'] }],
    });
    renderCheckout('/checkout?price_id=missing');

    expect(await screen.findByRole('heading', { name: 'Plan unavailable' })).toBeInTheDocument();
    expect(createCheckoutSession).not.toHaveBeenCalled();
  });

  it('resolves a named paid plan by tier instead of silently selecting the first plan', async () => {
    renderCheckout('/checkout?plan=pro');

    expect(await screen.findByRole('heading', { name: 'Pro Monthly', level: 2 })).toBeInTheDocument();
    await waitFor(() => {
      expect(createCheckoutSession).toHaveBeenCalledWith(expect.objectContaining({ price_id: 'price_pro' }));
    });
  });

  it.each(['/checkout', '/checkout?variant=control', '/checkout?plan=&price_id='])('never starts the first available offer without a selection at %s', async (route) => {
    renderCheckout(route);
    expect(await screen.findByRole('link', { name: 'View plans' })).toHaveAttribute('href', '/#plans');
    expect(createCheckoutSession).not.toHaveBeenCalled();
  });

  it.each(['/checkout?plan=pro', '/checkout'])('requires a specific offer for mixed-scope checkout at %s', async (route) => {
    const pro = pricing.monthly[1]!;
    getPlans.mockResolvedValue({
      ...pricing,
      monthly: [pro, {
        ...pro, plan_name: 'Aquila Pro', stripe_price_id: 'price_aquila',
        metadata: { app_entitlements: { 'web-console': {} } },
      }],
    });
    renderCheckout(route);
    expect(await screen.findByRole('heading', { name: route === '/checkout' ? 'Choose a plan' : 'Plan unavailable' })).toBeInTheDocument();
    expect(createCheckoutSession).not.toHaveBeenCalled();
  });

  it('preserves legacy monthly checkout when only the billing interval differs', async () => {
    const pro = pricing.monthly[1]!;
    getPlans.mockResolvedValue({
      ...pricing, yearly: [{ ...pro, plan_name: 'Pro Yearly', stripe_price_id: 'price_pro_year', billing_interval: 'year' }],
    });
    renderCheckout('/checkout?plan=pro');
    expect(await screen.findByRole('heading', { name: 'Pro Monthly' })).toBeInTheDocument();
    await waitFor(() => { expect(createCheckoutSession).toHaveBeenCalledWith(expect.objectContaining({ price_id: 'price_pro' })); });
  });

  it('routes legacy free links to current availability without promising a free installer or starting checkout', async () => {
    renderCheckout('/checkout?plan=free');

    expect(await screen.findByRole('heading', { name: 'Check download availability' })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'View downloads' })).toHaveAttribute('href', '/download');
    expect(screen.getByText(/may require a plan or trial/)).toBeInTheDocument();
    expect(screen.queryByText(/free edition|free downloads/i)).not.toBeInTheDocument();
    expect(getPlans).not.toHaveBeenCalled();
    expect(createCheckoutSession).not.toHaveBeenCalled();
  });

  it('shows introductory pricing details and retries a retryable session error', async () => {
    createCheckoutSession.mockRejectedValueOnce(new ApiError('Network interrupted', 'timeout'));
    getPlans.mockResolvedValue({
      ...pricing,
      monthly: [{
        ...pricing.monthly[0]!, intro_enabled: true, intro_amount_cents: 500, intro_periods: 1,
        billing_interval: 'year', metadata: { features: 'invalid' } as never,
      }],
    });
    renderCheckout();

    expect(await screen.findByText('Intro $5.00 for 1 month')).toBeInTheDocument();
    expect(await screen.findByText('Connection issue')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Retry checkout' }));
    await waitFor(() => { expect(createCheckoutSession).toHaveBeenCalledTimes(2); });
  });

  it('renders custom yearly plan details without invalid metadata and prevents retry for validation failures', async () => {
    createCheckoutSession.mockRejectedValue(new ApiError('Checkout parameters rejected', 'validation', 400, 'Choose a supported billing option'));
    getPlans.mockResolvedValue({
      ...pricing,
      monthly: [],
      yearly: [{
        ...pricing.monthly[0]!,
        plan_name: 'Enterprise annual',
        billing_interval: 'year',
        amount_cents: 0,
        stripe_price_id: 'price_enterprise',
        metadata: undefined,
      }],
    });
    renderCheckout('/checkout?price_id=price_enterprise');

    expect(await screen.findByRole('heading', { name: 'Enterprise annual', level: 2 })).toBeInTheDocument();
    expect(screen.getByText('Custom / year')).toBeInTheDocument();
    expect(await screen.findByText('Choose a supported billing option')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Retry checkout' })).toBeNull();
  });

  it('handles a catalog with non-array plan collections without selecting a plan', async () => {
    getPlans.mockResolvedValue({ ...pricing, monthly: null as never, yearly: null as never });
    renderCheckout('/checkout');

    expect(await screen.findByText('No active plans are available right now.')).toBeInTheDocument();
    expect(createCheckoutSession).not.toHaveBeenCalled();
  });

  it('renders the checkout shell without a selected plan when the catalog is empty', async () => {
    getPlans.mockResolvedValue({ ...pricing, monthly: [], yearly: [] });
    renderCheckout('/checkout');

    expect(await screen.findByRole('region', { name: 'Plan details' })).toBeInTheDocument();
    expect(screen.getByText('No active plans are available right now.')).toBeInTheDocument();
    expect(createCheckoutSession).not.toHaveBeenCalled();
  });

});
