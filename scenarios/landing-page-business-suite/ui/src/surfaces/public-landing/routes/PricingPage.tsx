import { useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { getPlans, type PlanOption, type PricingOverview } from '../../../shared/api';
import { formatOwnerPrice, planAppKeys } from '../presentation/commerce';
import { SiteShell } from '../site/SiteShell';

const meta = { title: 'Plans and pricing', description: 'Compare individual apps and subscriptions.', noindex: true };

export default function PricingPage() {
  const [catalog, setCatalog] = useState<PricingOverview>();
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    let active = true;
    getPlans().then(value => { if (active) setCatalog(value); })
      .catch(() => { if (active) setFailed(true); });
    return () => { active = false; };
  }, []);

  const all = [...(catalog?.monthly ?? []), ...(catalog?.yearly ?? [])];
  const plans = all.filter(p => p.display_enabled && !p.is_variable_amount && p.stripe_price_id &&
    p.bundle_key === catalog?.bundle.bundle_key && p.plan_name.trim() &&
    Number.isSafeInteger(p.amount_cents) && p.amount_cents >= 0 && /^[a-z]{3}$/i.test(p.currency) &&
    all.filter(other => other.stripe_price_id === p.stripe_price_id).length === 1);
  const individual = plans.filter(p => planAppKeys(p).length === 1);
  const other = plans.filter(p => planAppKeys(p).length !== 1);

  function offer(plan: PlanOption) {
    if (!catalog) return null;
    const annual = plan.billing_interval === 'year';
    const credits = plan.monthly_included_credits * catalog.bundle.display_credits_multiplier;
    return <article className="site-card site-offer" key={plan.stripe_price_id}>
      <h3>{plan.plan_name}</h3>
      <div className="site-checkout-price">
        <strong>{formatOwnerPrice({ ...plan, amount_cents: plan.amount_cents / (annual ? 12 : 1) }, navigator.language)}</strong> / month
      </div>
      {annual && <p>{formatOwnerPrice(plan, navigator.language)} billed yearly</p>}
      {credits > 0 && catalog.bundle.metadata?.subscription_credits === true &&
        <p>{credits.toLocaleString()} {catalog.bundle.display_credits_label} per month</p>}
      <Link className="button button-primary" to={'/checkout?price_id=' + encodeURIComponent(plan.stripe_price_id)}>
        {credits > 0 ? 'Review' : 'Continue with'} {plan.plan_name}
      </Link>
    </article>;
  }

  return <SiteShell meta={meta}>
    <div className="site-checkout">
      <header className="site-hero">
        <p className="eyebrow">{catalog?.bundle.environment === 'test' ? 'Stripe test mode · No real charges' : 'Subscriptions'}</p>
        <h1>Plans and pricing</h1>
      </header>
      {!plans.length && <p role="status">{failed || catalog ? 'No plans are available right now.' : 'Checking current prices…'}</p>}
      {!!individual.length && <section><h2>One app</h2><div className="site-offers">{individual.map(offer)}</div></section>}
      {!!other.length && <section><h2>{individual.length ? 'Other subscriptions' : 'Subscriptions'}</h2>
        <div className="site-offers">{other.map(offer)}</div></section>}
    </div>
  </SiteShell>;
}
