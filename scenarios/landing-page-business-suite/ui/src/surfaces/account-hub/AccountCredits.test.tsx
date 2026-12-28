import { fireEvent, screen, waitFor } from '@testing-library/react';
import { renderWithProviders as render } from '@vrooli/api-base/testing';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it, vi } from 'vitest';
import AccountCredits from './AccountCredits';

const mocks = vi.hoisted(() => ({ get: vi.fn(), plans: vi.fn(), checkout: vi.fn() }));
vi.mock('../../app/providers/useUserAuth', () => ({ useUserAuth: () => ({ isAuthenticated: true, isSessionLoading: false }) }));
vi.mock('../../shared/api/common', () => ({ apiGet: mocks.get }));
vi.mock('../../shared/api/landing', () => ({ getPlans: mocks.plans }));
vi.mock('../../shared/api/billing', () => ({ createCreditsCheckoutSession: mocks.checkout }));
vi.mock('../public-landing/site/SiteShell', () => ({ SiteShell: ({ children }: { children: React.ReactNode }) => <main>{children}</main> }));

describe('AccountCredits', () => {
  it('loads the authenticated account through the shared API suffix once', async () => {
    vi.stubGlobal('matchMedia', (media: string) => ({ matches: false, media, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }));
    mocks.get.mockImplementation((path: string) => Promise.resolve(path === '/business-accounts'
      ? { accounts: [{ id: 'account', display_name: 'My account', billing_email: 'buyer@example.invalid' }] }
      : { limits: { ai_credits: 100 }, remaining: { ai_credits: 100 }, wallet: { available: 10, on_hold: 0, holds: [], history: [], livemode: false } }));
    mocks.plans.mockResolvedValue({ bundle: { display_credits_label: 'credits', display_credits_multiplier: 1 }, monthly: [], yearly: [], credit_topups: [] });
    render(<MemoryRouter><AccountCredits /></MemoryRouter>, { withoutRouter: true });
    await waitFor(() => { expect(mocks.get).toHaveBeenCalledWith('/business-accounts'); });
    expect(await screen.findByRole('button', { name: 'Billing account' })).toHaveTextContent('My account');
    expect(screen.getByText(/participating apps/)).toBeVisible();
    expect(screen.queryByRole('heading', { name: 'Add credits' })).toBeNull();
  });

  it('buys a chosen amount within the catalog range and blocks amounts off a step', async () => {
    vi.stubGlobal('matchMedia', (media: string) => ({ matches: false, media, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }));
    mocks.get.mockImplementation((path: string) => Promise.resolve(path === '/business-accounts'
      ? { accounts: [{ id: 'account', display_name: 'My account', billing_email: 'buyer@example.invalid' }] }
      : { limits: {}, remaining: {}, wallet: { available: 0, on_hold: 0, holds: [], history: [], livemode: false } }));
    const topup = { plan_tier: 'credits', billing_interval: 'one_time', currency: 'usd', intro_enabled: false, monthly_included_credits: 0, one_time_bonus_credits: 0, display_enabled: true, display_weight: 0 };
    mocks.plans.mockResolvedValue({
      bundle: { credits_per_usd: 1_000_000, display_credits_label: 'credits', display_credits_multiplier: 0.001 }, monthly: [], yearly: [],
      credit_topups: [
        { ...topup, plan_name: 'Choose your credits', stripe_price_id: 'credits_custom_usd', amount_cents: 0, is_variable_amount: true, variable_amount: { min_cents: 500, max_cents: 50000, step_cents: 100, default_cents: 2500 } },
        { ...topup, plan_name: '$10 credits', stripe_price_id: 'price_10', amount_cents: 1000 },
      ],
    });
    mocks.checkout.mockReturnValue(new Promise(() => {}));
    render(<MemoryRouter><AccountCredits /></MemoryRouter>, { withoutRouter: true });
    const input = await screen.findByLabelText('Choose your credits');
    expect(input).toHaveValue(25);
    fireEvent.change(input, { target: { value: '25.50' } });
    expect(screen.getByRole('button', { name: 'Buy credits' })).toBeDisabled();
    fireEvent.change(input, { target: { value: '40' } });
    expect(screen.getByText('40,000 credits')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Buy .*40/ }));
    await waitFor(() => { expect(mocks.checkout).toHaveBeenCalledWith(expect.objectContaining({ price_id: 'credits_custom_usd', amount_cents: 4000, business_account_id: 'account' })); });
    expect(screen.getByRole('button', { name: /\$10 credits/ })).toBeInTheDocument();
  });
});
