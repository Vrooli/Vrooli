import type { PlanOption, PricingOverview } from '../../../shared/api/types';
import { formatOwnerPrice, planAppKeys } from '../presentation/commerce';

/** One amount a visitor can buy. `href` opens the owner's checkout for exactly this price. */
export interface Rate { cents: number; currency: string; href: string; apps: string[]; features: string[]; name: string }
/** A plan as the visitor thinks of it: one name, up to two ways to pay. */
export interface Plan { tier: string; name: string; audience: string; month?: Rate; year?: Rate }
export interface Offers {
  /** Plans that cover every app, smallest first. */
  suite: Plan[];
  /** Plans that cover one app, by app key. */
  single: Readonly<Record<string, Plan>>;
}

const text = (value: unknown): string => typeof value === 'string' ? value.trim() : '';
export const checkoutPath = (priceId: string): string => `/checkout?price_id=${encodeURIComponent(priceId)}`;

function sellable(plan: PlanOption, bundle: string): boolean {
  return plan.display_enabled && plan.kind === 'subscription' && !plan.is_variable_amount && plan.bundle_key === bundle
    && Number.isSafeInteger(plan.amount_cents) && plan.amount_cents > 0 && /^[a-z]{3}$/i.test(plan.currency)
    && (plan.billing_interval === 'month' || plan.billing_interval === 'year');
}

/**
 * Whatever the owner's catalog sells today. The page names no price IDs, so a
 * price that Stripe replaces can never go stale here.
 */
export function readOffers(pricing: PricingOverview | undefined, link: (path: string) => string): Offers {
  const suite = new Map<string, Plan & { rank?: number }>(), single: Record<string, Plan> = {};
  if (!pricing) return { suite: [], single };
  for (const plan of [...pricing.monthly, ...pricing.yearly].filter(entry => sellable(entry, pricing.bundle.bundle_key))) {
    const apps = planAppKeys(plan), metadata = plan.metadata ?? {};
    const features = Array.isArray(metadata.features) ? metadata.features.map(text).filter(Boolean).slice(0, 4) : [];
    const rate: Rate = { apps, features, name: plan.plan_name, cents: plan.amount_cents, currency: plan.currency, href: link(checkoutPath(plan.stripe_price_id)) };
    // Exactly one app key scopes a plan to that app; a suite plan lists every
    // app it covers, so counting keys would misfile it as neither single nor
    // suite and drop it from the page.
    const singleApp = apps.length === 1;
    const key = singleApp ? apps.join() : plan.plan_tier;
    const known = singleApp ? single[key] : suite.get(key);
    const next: Plan & { rank?: number } = known ?? { tier: plan.plan_tier, name: plan.plan_name, audience: text(metadata.audience) || plan.plan_name, rank: plan.plan_rank };
    next[plan.billing_interval === 'year' ? 'year' : 'month'] = rate;
    if (singleApp) single[key] = next;
    else suite.set(key, next);
  }
  return { suite: [...suite.values()].sort((a, b) => (a.rank ?? 0) - (b.rank ?? 0)), single };
}

/** Whole amounts lose their empty cents: $29, not $29.00. */
export function shortPrice(cents: number, currency: string, locale: string): string {
  return formatOwnerPrice({ amount_cents: cents, currency }, locale).replace(/[.,]00(?=\D*$)/, '');
}

/** What paying yearly saves on every plan offered, as a whole percent. */
export function yearlySaving(plans: readonly Plan[]): number {
  if (plans.some(({ month, year }) => month && year && (month.currency !== year.currency ||
    JSON.stringify(month.apps) !== JSON.stringify(year.apps)))) return 0;
  const savings = plans.flatMap(({ month, year }) => month && year ? [Math.floor((1 - year.cents / (12 * month.cents)) * 100 + 1e-9)] : []);
  return savings.length ? Math.max(0, Math.min(...savings)) : 0;
}
