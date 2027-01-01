// provider-free-exception: covers the pure catalog-to-offers projection and prop-fed pricing render, with no commerce/API/provider effects.
import { afterEach, describe, expect, it } from 'vitest';
import { cleanup, fireEvent, screen, within } from '@testing-library/react';
import { renderWithProviders as render } from '@vrooli/api-base/testing';
import type { PlanOption, PricingOverview } from '../../../shared/api/types';
import type { Block } from '../presentation/types';
import { releasedApps, type NightModel } from './nightModel';
import type { NightProduct } from './nightModel';
import { readOffers } from './offers';
import { Fare, Prices } from './Prices';

afterEach(cleanup);

const SUITE_APPS = { 'web-console': {}, 'system-monitor': {}, 'prompt-manager': {} };

function plan(over: Partial<PlanOption>): PlanOption {
  return {
    plan_name: '', plan_tier: '', billing_interval: 'month', amount_cents: 0, currency: 'usd',
    intro_enabled: false, stripe_price_id: '', monthly_included_credits: 0, one_time_bonus_credits: 0,
    display_enabled: true, display_weight: 0, bundle_key: 'business_suite', kind: 'subscription',
    is_variable_amount: false, ...over,
  };
}

/**
 * The live public catalog as the landing API serves it: the suite tiers list
 * every app they cover, while an app-scoped plan lists just that app.
 */
const livePricing: PricingOverview = {
  bundle: { bundle_key: 'business_suite', name: 'Vrooli Business Suite', stripe_product_id: 'prod_live', credits_per_usd: 1_000_000, display_credits_multiplier: 0.001, display_credits_label: 'credits' },
  monthly: [
    plan({ plan_name: 'Aquila Plus', plan_tier: 'solo', amount_cents: 1000, stripe_price_id: 'price_app_month', metadata: { app_entitlements: { 'web-console': {} }, features: ['Aquila only'] } }),
    plan({ plan_name: 'Solo', plan_tier: 'solo', amount_cents: 2900, stripe_price_id: 'price_solo_month', plan_rank: 1, metadata: { audience: 'Just me', features: ['Every app'], app_entitlements: SUITE_APPS } }),
    plan({ plan_name: 'Pro', plan_tier: 'pro', amount_cents: 7900, stripe_price_id: 'price_pro_month', plan_rank: 2, metadata: { audience: 'Every day', app_entitlements: SUITE_APPS } }),
  ],
  yearly: [
    plan({ plan_name: 'Solo', plan_tier: 'solo', billing_interval: 'year', amount_cents: 23900, stripe_price_id: 'price_solo_year', plan_rank: 1, metadata: { audience: 'Just me', app_entitlements: SUITE_APPS } }),
    plan({ plan_name: 'Pro', plan_tier: 'pro', billing_interval: 'year', amount_cents: 64800, stripe_price_id: 'price_pro_year', plan_rank: 2, metadata: { audience: 'Every day', app_entitlements: SUITE_APPS } }),
  ],
  updated_at: '2026-12-29T00:00:00Z',
};

const link = (path: string) => path;

describe('readOffers', () => {
  it('keeps every-app tiers in the suite even though they list all their apps', () => {
    const { suite, single } = readOffers(livePricing, link);
    expect(suite.map(entry => entry.tier)).toEqual(['solo', 'pro']);
    expect(suite[0]).toMatchObject({ name: 'Solo', audience: 'Just me', month: { cents: 2900 }, year: { cents: 23900 } });
    expect(suite[1]).toMatchObject({ name: 'Pro', month: { cents: 7900 }, year: { cents: 64800 } });
    expect(suite[0]?.month?.href).toBe('/checkout?price_id=price_solo_month');
  });

  it('keeps a plan scoped to one app out of the suite', () => {
    const { suite, single } = readOffers(livePricing, link);
    expect(single['web-console']).toMatchObject({ name: 'Aquila Plus', month: { cents: 1000 } });
    expect(suite.some(entry => entry.name === 'Aquila Plus')).toBe(false);
  });

  it('still finds suite tiers that carry no app list at all (fallback catalog)', () => {
    const fallback: PricingOverview = {
      ...livePricing,
      monthly: [plan({ plan_name: 'Solo', plan_tier: 'solo', amount_cents: 2900, stripe_price_id: 'price_solo', plan_rank: 1 })],
      yearly: [],
    };
    const { suite } = readOffers(fallback, link);
    expect(suite).toHaveLength(1);
    expect(suite[0]?.month?.cents).toBe(2900);
  });
});

function nightProduct(key: string, name: string, world: NightProduct['world']): NightProduct {
  return { key, slug: key, name, tagline: '', href: `/apps/${key}`, detailLabel: name, world, icon: `${key}.svg` };
}

function pricingModel(pricing: PricingOverview): NightModel {
  return {
    bar: { brand: { name: 'Vrooli', href: '/' }, label: 'Main', menuLabel: 'Menu', links: [] },
    foot: { label: 'Footer', links: [] },
    products: [
      nightProduct('web-console', 'Aquila', 'aquila'),
      nightProduct('system-monitor', 'Vega', 'vega'),
      nightProduct('prompt-manager', 'Worlds', 'worlds'),
    ],
    offers: readOffers(pricing, link),
    locale: 'en-US', downloadHref: '/download', pricesHref: '/#plans',
    released: new Map([['web-console', 'open'], ['system-monitor', 'open'], ['prompt-manager', 'open']]),
    display: () => ({}),
    link,
  };
}

const pricingBlock: Block<'pricing'> = {
  id: 'plans', kind: 'pricing', variant: 'compact', version: 1,
  content: { heading: 'Choose your plan', description: '', plan_refs: [], actions: [] },
};

describe('Prices', () => {
  it('shows only the selected billing period’s benefits and covered downloads', () => {
    const yearly = livePricing.yearly.map(row => ({ ...row, metadata: {
      ...row.metadata, features: ['Annual support'], app_entitlements: { 'web-console': {}, 'prompt-manager': {} },
    } }));
    const model = pricingModel({ ...livePricing, yearly });
    model.released = new Map([['web-console', 'plan']]);
    render(<Prices block={pricingBlock} model={model} />);
    const card = within(screen.getByRole('heading', { name: 'Business Suite' }).closest('article')!);
    fireEvent.click(screen.getByRole('button', { name: /Yearly/ }));
    expect(card.getByText('Annual support')).toBeVisible();
    expect(card.queryByText('Every app')).toBeNull();
    expect(card.getByText('Installer listed · Aquila')).toBeVisible();
    expect(card.getByText('Download waitlist · Worlds')).toBeVisible();
    expect(card.queryByText(/Vega/)).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Monthly' }));
    expect(card.queryByText('Annual support')).toBeNull();
    expect(card.getByText('Download waitlist · Vega, Worlds')).toBeVisible();
  });

  it('shows the actual annual charge for the selected checkout before the monthly equivalent', () => {
    render(<Prices block={pricingBlock} model={pricingModel(livePricing)} />);
    const card = within(screen.getByRole('heading', { name: 'All three' }).closest('article')!);
    fireEvent.click(screen.getByRole('button', { name: /Yearly/ }));
    expect(card.getByText('$239')).toBeInTheDocument();
    expect(card.getByText('billed yearly · about $19.92 per month')).toBeVisible();
    expect(card.getByRole('link')).toHaveAttribute('href', '/checkout?price_id=price_solo_year');
    fireEvent.click(card.getByRole('radio', { name: 'Every day' }));
    expect(card.getByText('$648')).toBeInTheDocument();
    expect(card.getByText('billed yearly · $54 per month')).toBeVisible();
    expect(card.getByRole('link')).toHaveAttribute('href', '/checkout?price_id=price_pro_year');
    fireEvent.click(screen.getByRole('button', { name: 'Monthly' }));
    expect(card.getByText('$79')).toBeInTheDocument();
    expect(card.getByRole('link')).toHaveAttribute('href', '/checkout?price_id=price_pro_month');
  });

  it('distinguishes a plan-only preview and waitlisted apps from free downloads', () => {
    const model = pricingModel(livePricing);
    model.released = new Map([['web-console', 'plan']]);
    render(<><Prices block={pricingBlock} model={model} /><Fare model={model} product={model.products[0]!} /></>);
    expect(screen.getByText('Aquila · Plan or trial')).toBeVisible();
    expect(screen.getByText('Sign in with a plan or trial')).toBeVisible();
    expect(screen.getByText('Worlds · Waitlist')).toBeVisible();
    expect(screen.getByRole('heading', { name: 'Business Suite' })).toBeVisible();
    expect(screen.getByText('Download waitlist · Vega, Worlds')).toBeVisible();
    expect(screen.queryByText('All three apps')).toBeNull();
    expect(screen.getByRole('link', { name: 'Get Solo' })).toHaveAttribute('href', '/checkout?price_id=price_solo_month');
    expect(screen.queryByText('No sign-up')).toBeNull();
    expect(screen.queryByText('$0')).toBeNull();
  });

  it('renders the every-app bundle beside the app-specific price', () => {
    render(<Prices block={pricingBlock} model={pricingModel(livePricing)} />);

    // Bundle card: the missing row, with the $29/mo tier and its checkout CTA.
    const bundleHeading = screen.getByRole('heading', { name: 'All three' });
    expect(bundleHeading).toBeInTheDocument();
    expect(screen.getByText('$29')).toBeInTheDocument();
    const bundleCta = screen.getByRole('link', { name: 'Get Solo' });
    expect(bundleCta).toHaveAttribute('href', '/checkout?price_id=price_solo_month');

    // App-specific card: the plan scoped to Aquila.
    expect(screen.getByRole('heading', { name: 'One app' })).toBeInTheDocument();
    expect(screen.getByText('$10')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Get Aquila Plus' })).toHaveAttribute('href', '/checkout?price_id=price_app_month');

    // Free card stays.
    expect(screen.getByRole('heading', { name: 'Free' })).toBeInTheDocument();
  });
});

it('uses only deliverable releases when describing access', () => {
  const app = { app_key: 'web-console', bundle_key: 'suite', name: 'Aquila' };
  const gated = { ...app, id: 1, release_version: '0.0.3', platform: 'linux', artifact_url: '', requires_entitlement: true };
  const open = { ...gated, id: 2, platform: 'mac', requires_entitlement: false };
  expect(releasedApps([{ ...app, platforms: [gated, { ...open, id: 0 }] }]).get(app.app_key)).toBe('plan');
  expect(releasedApps([{ ...app, platforms: [gated, open] }]).get(app.app_key)).toBe('mixed');
  expect(releasedApps([{ ...app, platforms: [open] }]).get(app.app_key)).toBe('open');
  expect(releasedApps([{ ...app, platforms: [] }]).has(app.app_key)).toBe(false);
});
