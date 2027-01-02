// provider-free-exception: tests pure owner-fact projection and prop-fed pricing rendering, with no commerce/API/provider effects.
import { afterEach, describe, expect, it } from 'vitest';
import { cleanup, fireEvent, screen } from '@testing-library/react';
import { renderWithProviders as render } from '@vrooli/api-base/testing';
import { decodeProductPresentation } from './decode';
import { publicConfig } from './publicTestFixtures';
import { ownerPlan, ownerPricing } from './commerceFixtures';
import { resolvePricing, yearlySavingsPercent } from './commerce';
import { PresentationPage } from './PresentationPage';
import { actionKey, type Block } from './types';
import { resolvePublicActions } from './publicIntegration';
afterEach(cleanup);
const block: Block<'pricing'> = { id: 'plans', kind: 'pricing', variant: 'compact', version: 1, content: { heading: 'Configured plans', description: 'Configured terms', plan_refs: ['price-year', 'price-month'], actions: [{ kind: 'purchase', label: 'Choose monthly', accessible_label: 'Choose monthly', plan_ref: 'price-month' }] } };
function fixture() { const wire = publicConfig().presentation; if (!wire) throw new Error('fixture'); const p = decodeProductPresentation(wire); p.page.blocks = [structuredClone(block)]; return p; }
describe('owner-fed pricing', () => {
  it('renders only the curated display fields of a plan, never raw catalog metadata', () => {
    const p = fixture(); const pricing = structuredClone(ownerPricing);
    pricing.monthly = [{ ...ownerPlan, plan_name: 'Solo', metadata: { subtitle: 'Curated subtitle', badge: 'Most popular', highlight: true, cta_label: 'ignored here', features: ['Curated feature'], internal_note: 'PRIVATE-INTERNAL', credit_policy: 'PRIVATE-POLICY' } }];
    const resolved = resolvePricing(p, pricing);
    render(<PresentationPage presentation={p} resolvedPricing={resolved} />);
    expect(screen.getByRole('heading', { name: 'Solo' })).toBeInTheDocument();
    expect(screen.getByText('Curated subtitle')).toBeInTheDocument();
    expect(screen.getByText('Most popular')).toBeInTheDocument();
    expect(screen.getByText('Curated feature')).toBeInTheDocument();
    expect(document.querySelector('[data-price-ref="price-month"]')).toHaveAttribute('data-highlight');
    expect(document.body).not.toHaveTextContent(/PRIVATE-INTERNAL|PRIVATE-POLICY|ignored here/);
  });
  it('shows app coverage and compares only matching currencies and app grants', () => {
    const p = fixture();
    p.spotlights = [
      { app_key: 'example-app', slug: 'example', name: 'Example App', tagline: '', description: '', detail_route: '/apps/example' },
      { app_key: 'second-app', slug: 'second', name: 'Second App', tagline: '', description: '', detail_route: '/apps/second' },
    ];
    const pricing = structuredClone(ownerPricing);
    pricing.monthly[0]!.metadata = { app_entitlements: { 'example-app': { features: ['private-claim'] } } };
    pricing.yearly[0]!.metadata = { app_entitlements: { 'example-app': {}, 'second-app': {} } };
    render(<PresentationPage presentation={p} resolvedPricing={resolvePricing(p, pricing)} />);
    expect(screen.getByRole('list', { name: 'Includes' })).toHaveTextContent('Example App');
    expect(screen.getByRole('list', { name: 'Includes' })).not.toHaveTextContent('Second App');
    expect(document.body).not.toHaveTextContent('private-claim');
    const yearly = screen.getByRole('button', { name: /Yearly/ });
    expect(yearly).not.toHaveTextContent('Save');
    fireEvent.click(yearly);
    expect(screen.getByRole('list', { name: 'Includes' })).toHaveTextContent('Second App');
  });
  it('separates standalone and multi-app offers when both are available', () => {
    const p = fixture();
    const pricingBlock = p.page.blocks[0] as Block<'pricing'>;
    pricingBlock.content.plan_refs.push('suite-month', 'suite-year');
    const single = { app_entitlements: { 'example-app': {} } };
    const suite = { app_entitlements: { 'example-app': {}, 'second-app': {} } };
    const pricing = structuredClone(ownerPricing);
    pricing.monthly = [
      { ...pricing.monthly[0]!, plan_name: 'One app', metadata: single },
      { ...pricing.monthly[0]!, stripe_price_id: 'suite-month', plan_name: 'Two apps', metadata: suite },
    ];
    pricing.yearly = [
      { ...pricing.yearly[0]!, plan_name: 'One app yearly', metadata: single },
      { ...pricing.yearly[0]!, stripe_price_id: 'suite-year', plan_name: 'Two apps yearly', metadata: suite },
    ];
    render(<PresentationPage presentation={p} resolvedPricing={resolvePricing(p, pricing)} />);
    const standalone = screen.getByRole('region', { name: 'Single-app subscriptions' });
    const combined = screen.getByRole('region', { name: 'Multi-app and other subscriptions' });
    expect(standalone).toHaveTextContent('One app subscription');
    expect(combined).toHaveTextContent('2 apps included');
    const yearly = screen.getByRole('button', { name: /Yearly/ });
    expect(yearly).toHaveTextContent('Save up to 17%');
    fireEvent.click(yearly);
    expect(standalone).toHaveTextContent('One app yearly');
    expect(combined).toHaveTextContent('Two apps yearly');
  });
  it('routes repeated configured download CTAs through the unique owner observation', () => {
    const wire = publicConfig().presentation; if (!wire) throw new Error('fixture');
    const p = decodeProductPresentation(wire);
    const action = { kind: 'download' as const, app_key: 'example-app', label: 'Configured download', accessible_label: 'Configured download' };
    p.page.display.shell.header_action = action;
    p.page.blocks = [{ id: 'closing', kind: 'closing-action', variant: 'plain', version: 1, content: { heading: 'Configured closing', description: '', actions: [action, action] } }];
    wire.actions = [{ $typeName: 'vrooli.landing_page_business_suite.v1.shared.ResolvedPresentationAction', key: actionKey(action), status: 'ready', href: '/apps/example/download', reason: '', appKey: 'example-app', planRef: '' }];
    render(<PresentationPage presentation={p} resolvedActions={resolvePublicActions(wire, p, '/proxy')} />);
    const links = screen.getAllByRole('link', { name: 'Configured download' }); expect(links).toHaveLength(3);
    for (const link of links) expect(link).toHaveAttribute('href', '/proxy/apps/example/download');
  });
  it('shows exact source amounts per interval with a real-pair savings toggle and owner-only actions', () => {
    const p = fixture(); const { container } = render(<PresentationPage presentation={p} resolvedPricing={resolvePricing(p, ownerPricing)} resolvedActions={{ [actionKey(block.content.actions[0]!)]: { status: 'ready', href: '/owner-checkout' } }} />);
    // Both intervals resolve for the same tier, so the toggle opens on monthly.
    expect(screen.getByText('$12.34')).toBeInTheDocument();
    expect(screen.getByText('Billed monthly')).toBeInTheDocument();
    expect(screen.queryByText('$123.45')).not.toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Choose monthly' })).toHaveAttribute('href', '/owner-checkout');
    // 12345 vs 12 × 1234 is a real 17% pair saving, shown on the yearly control.
    expect(yearlySavingsPercent({ amount_cents: 12345 }, { amount_cents: 1234 })).toBe(17);
    const yearlyToggle = screen.getByRole('button', { name: /Yearly/ });
    expect(yearlyToggle).toHaveTextContent('Save 17%');
    fireEvent.click(yearlyToggle);
    expect(screen.getByText('$123.45')).toBeInTheDocument();
    expect(screen.getByText('Billed yearly')).toBeInTheDocument();
    expect(screen.queryByText('$12.34')).not.toBeInTheDocument();
    expect([...container.querySelectorAll('.commerce-grid [data-price-ref]')].map(node => node.getAttribute('data-price-ref'))).toEqual(['price-year']);
  });
  it.each(['missing', 'hidden', 'duplicate', 'invalid', 'wrong-bundle', 'variable'])('keeps %s owner prices unavailable without inventing plans', kind => {
    const p = fixture(); const pricing = structuredClone(ownerPricing);
    p.diagnostics.preview = true;
    pricing.monthly = kind === 'missing' ? [] : kind === 'duplicate' ? [ownerPlan, ownerPlan] : [{ ...ownerPlan, display_enabled: kind !== 'hidden', amount_cents: kind === 'invalid' ? -1 : ownerPlan.amount_cents, bundle_key: kind === 'wrong-bundle' ? 'private' : 'example', is_variable_amount: kind === 'variable' }];
    const resolved = resolvePricing(p, pricing); expect(resolved['price-month']?.status).toBe('unavailable');
    render(<PresentationPage presentation={p} resolvedPricing={resolved} />);
    expect(screen.queryByText('$12.34')).not.toBeInTheDocument(); expect(screen.queryByRole('link', { name: 'Choose monthly' })).not.toBeInTheDocument();
  });
  it('does not render stale catalog references as public offer cards or checkout links', () => {
    const p = fixture(); const pricing = structuredClone(ownerPricing);
    pricing.monthly = []; pricing.yearly = [];
    render(<PresentationPage presentation={p} resolvedPricing={resolvePricing(p, pricing)} />);
    expect(document.querySelector('.commerce-card[data-price-ref]')).toBeNull();
    expect(screen.queryByRole('link', { name: 'Choose monthly' })).not.toBeInTheDocument();
    expect(screen.getByRole('status')).toHaveTextContent('Owner unavailable');
  });
  it('renders unavailable preview without providers, fetches or product fallbacks', () => {
    const p = fixture(); p.diagnostics.preview = true; render(<PresentationPage presentation={p} />);
    expect(screen.getAllByText('Owner unavailable')).toHaveLength(2);
    expect(screen.queryByText(/\$/)).not.toBeInTheDocument(); expect(document.body).not.toHaveTextContent(/Aquila|Browser Automation/);
  });
  it('formats source currency and zero without a synthetic free tier or monthly annual conversion', () => {
    const p = fixture(); p.page.locale = 'de'; const pricing = structuredClone(ownerPricing);
    pricing.monthly = [{ ...ownerPlan, amount_cents: 0, currency: 'eur' }];
    render(<PresentationPage presentation={p} resolvedPricing={resolvePricing(p, pricing)} />);
    expect(screen.getByText('0,00 €')).toBeInTheDocument();
    const yearly = screen.getByRole('button', { name: /Yearly/ });
    expect(yearly).not.toHaveTextContent('Save');
    fireEvent.click(yearly);
    expect(screen.getByText('123,45 $')).toBeInTheDocument();
    // A zero-amount pair never produces a savings claim.
    expect(yearlySavingsPercent({ amount_cents: 12345 }, { amount_cents: 0 })).toBe(0);
  });
});
