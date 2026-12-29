// provider-free-exception: covers the pure catalog-to-offers projection and prop-fed pricing render, with no commerce/API/provider effects.
import { afterEach, describe, expect, it } from 'vitest';
import { cleanup, render, screen } from '@testing-library/react';
import type { PlanOption, PricingOverview } from '../../../shared/api/types';
import type { Block } from '../presentation/types';
import type { NightModel } from './nightModel';
import type { NightProduct } from './nightModel';
import { readOffers } from './offers';
import { Prices } from './Prices';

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
    released: new Set(['web-console']),
    display: () => ({}),
    link,
  };
}

const pricingBlock: Block<'pricing'> = {
  id: 'plans', kind: 'pricing', variant: 'compact', version: 1,
  content: { heading: 'Choose your plan', description: '', plan_refs: [], actions: [] },
};

describe('Prices', () => {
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
