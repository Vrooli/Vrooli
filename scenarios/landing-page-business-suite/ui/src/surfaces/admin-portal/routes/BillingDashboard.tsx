import { useNavigate } from 'react-router-dom';
import { AdminLayout } from '../components/AdminLayout';
import { PageHeader } from '../components/PageHeader';
import { AdminStatusGrid } from '../components/AdminStatusGrid';
import { Button } from '../../../shared/ui/button';
import {
  CreditCard,
  Key,
  Layers,
  RefreshCw,
  AlertTriangle,
  CheckCircle,
  Info,
  Tag,
} from 'lucide-react';
import { LAYOUT } from '../config/layout.constants';
import { useAdminHome } from '../hooks/useAdminHome';
import { isStripeFullyConfigured, isStripePartiallyConfigured } from '../services/billing.service';
import { useAdminRevenue } from '../hooks/useAdminRevenue';
import { RevenueByCampaign } from '../components/TrafficAttributionSection';
import { buildDateRange } from '../controllers/analyticsController';

/**
 * Billing Dashboard - Entry point for payment and monetization management
 *
 * Provides quick flows, stats, and navigation for:
 * - Stripe configuration
 * - Subscription plans/tiers
 * - AI API keys
 */
export function BillingDashboard() {
  const navigate = useNavigate();
  const { summary: revenue, error: revenueError, loading: revenueLoading } = useAdminRevenue();
  const revenueEmpty = revenue?.sample_size === 0;
  const displayRevenue = revenue && !revenueEmpty ? revenue : null;

  const {
    stripeSettings,
    stripeLoading,
    stripeError,
    refreshStripeStatus,
  } = useAdminHome();

  const stripeConfigured = isStripeFullyConfigured(stripeSettings);
  const stripePartial = isStripePartiallyConfigured(stripeSettings);

  return (
    <AdminLayout maxWidth="wide">
      <div className={LAYOUT.sectionSpacing}>
        <PageHeader
          title="Billing Dashboard"
          icon={CreditCard}
          iconBgClass="bg-app-warning/10"
          iconColorClass="text-app-warning"
          testId="billing-dashboard-header"
        />

        <div className="mb-8 grid gap-4 md:grid-cols-2 xl:grid-cols-4" data-testid="billing-revenue-rollup">
          {revenueError && <div className="md:col-span-2 xl:col-span-4 rounded-xl border border-app-warning/30 bg-app-warning/10 p-4 text-sm text-app-warning">Revenue observations are temporarily unavailable.</div>}
          {!revenueLoading && !revenueError && !revenue && <div className="md:col-span-2 xl:col-span-4 rounded-xl border border-app-foreground/10 bg-app-foreground/5 p-4 text-sm text-app-muted-foreground">No revenue observation is available yet.</div>}
          {!revenueLoading && !revenueError && revenueEmpty && <div className="md:col-span-2 xl:col-span-4 rounded-xl border border-app-info/30 bg-app-info/10 p-4 text-sm text-app-info">The tenant has no active subscriptions yet; revenue figures will appear after the first eligible subscription.</div>}
          <div className="rounded-xl border border-app-foreground/10 bg-app-foreground/5 p-5">
            <p className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">Monthly recurring revenue</p>
            <p className="mt-2 text-3xl font-semibold text-app-success">{displayRevenue ? `${displayRevenue.currency.toUpperCase()} ${(displayRevenue.mrr_minor / 100).toFixed(2)}` : '—'}</p>
            <p className="mt-1 text-xs text-app-muted-foreground">{displayRevenue?.active_subscriptions ?? 'No sample'} active subscriptions · <a className="underline" href="/docs/concepts/MRR.md">calculation notes</a></p>
          </div>
          <div className="rounded-xl border border-app-foreground/10 bg-app-foreground/5 p-5">
            <p className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">Revenue today</p>
            <p className="mt-2 text-3xl font-semibold text-app-success">{displayRevenue ? `${displayRevenue.currency.toUpperCase()} ${(displayRevenue.revenue_today_minor / 100).toFixed(2)}` : '—'}</p>
            <p className="mt-1 text-xs text-app-muted-foreground">Successful payments since midnight</p>
          </div>
          <div className="rounded-xl border border-app-foreground/10 bg-app-foreground/5 p-5">
            <p className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">Churn, 30 days</p>
            <p className="mt-2 text-3xl font-semibold text-app-warning">{displayRevenue ? `${displayRevenue.churn_rate_percent.toFixed(1)}%` : '—'}</p>
            <p className="mt-1 text-xs text-app-muted-foreground">{displayRevenue?.subscriptions_churned_window ?? 'No sample'} cancellations</p>
          </div>
          <div className="rounded-xl border border-app-foreground/10 bg-app-foreground/5 p-5">
            <p className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">Credit balance</p>
            <p className="mt-2 text-3xl font-semibold text-app-info">{displayRevenue ? displayRevenue.credit_balance_total.toLocaleString() : '—'}</p>
            <p className="mt-1 text-xs text-app-muted-foreground">{displayRevenue?.credit_burned_window ?? 'No sample'} burned in 30 days</p>
          </div>
          {revenue?.observed_at && <p className="md:col-span-2 xl:col-span-4 text-xs text-app-muted-foreground">Observed {new Date(revenue.observed_at).toLocaleString()} · {String(revenue.usage_records_window)} usage records in 30 days{revenue.currency_excluded_count > 0 ? ` · ${String(revenue.currency_excluded_count)} currency excluded` : ''}</p>}
        </div>

        <div className="mb-8">
          <RevenueByCampaign range={buildDateRange(30)} />
        </div>

        {/* Quick Flows */}
        <div className="mb-8" data-testid="billing-quick-flows">
          <p className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground mb-4">
            Quick flows
          </p>
          <div className="grid gap-4 md:grid-cols-4">
            <QuickFlowCard
              title="Configure Stripe"
              description="Set up Stripe API keys for payment processing"
              icon={CreditCard}
              iconBg="bg-app-warning/20"
              iconColor="text-app-warning"
              onClick={() => { navigate('/admin/billing'); }}
              testId="flow-stripe"
            />
            <QuickFlowCard
              title="Manage plans"
              description="Configure subscription tiers and pricing"
              icon={Layers}
              iconBg="bg-app-accent/20"
              iconColor="text-app-accent"
              onClick={() => { navigate('/admin/tiers'); }}
              testId="flow-plans"
              badge="Ready"
            />
            <QuickFlowCard
              title="AI API keys"
              description="Configure keys for AI providers"
              icon={Key}
              iconBg="bg-app-primary/20"
              iconColor="text-app-primary"
              onClick={() => { navigate('/admin/api-keys'); }}
              testId="flow-api-keys"
            />
            <QuickFlowCard
              title="Coupons"
              description="Manage discount codes and intro pricing"
              icon={Tag}
              iconBg="bg-app-success/20"
              iconColor="text-app-success"
              onClick={() => { navigate('/admin/coupons'); }}
              testId="flow-coupons"
            />
          </div>
        </div>

        {/* Stripe Status */}
        <div
          className="mb-8 rounded-2xl border border-app-foreground/10 bg-app-foreground/5 p-6"
          data-testid="billing-stripe-status"
        >
          <div className="flex flex-col gap-3 md:flex-row md:items-center md:justify-between mb-6">
            <div>
              <p className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">
                Stripe configuration
              </p>
              <h2 className="text-xl font-semibold text-app-foreground mt-1">
                Payment processing status
              </h2>
            </div>
            <div className="flex gap-2">
              <Button
                size="sm"
                variant="outline"
                onClick={() => { void refreshStripeStatus(); }}
                className="gap-2"
                data-testid="billing-stripe-refresh"
              >
                <RefreshCw className="h-4 w-4" />
                Refresh
              </Button>
              <Button
                size="sm"
                onClick={() => { navigate('/admin/billing'); }}
              >
                Configure Stripe
              </Button>
            </div>
          </div>

          {stripeLoading ? (
            <div className="grid gap-3 sm:grid-cols-3">
              {[0, 1, 2].map((i) => (
                <div key={i} className="h-16 rounded-xl bg-app-foreground/5 animate-pulse" />
              ))}
            </div>
          ) : stripeError ? (
            <div className="rounded-xl border border-app-danger/30 bg-app-danger/10 px-4 py-3 text-sm text-app-danger flex items-center gap-3">
              <AlertTriangle className="h-4 w-4" />
              <span>{stripeError}</span>
              <Button size="sm" variant="ghost" onClick={() => { void refreshStripeStatus(); }}>
                Retry
              </Button>
            </div>
          ) : (
            <>
              <AdminStatusGrid
                columns={3}
                items={[
                  {
                    label: 'Publishable key',
                    status: stripeSettings?.publishable_key_set ? 'success' : 'warning',
                    description: stripeSettings?.publishable_key_set ? 'Configured' : 'Missing',
                  },
                  {
                    label: 'Secret key',
                    status: stripeSettings?.secret_key_set ? 'success' : 'warning',
                    description: stripeSettings?.secret_key_set ? 'Configured' : 'Missing',
                  },
                  {
                    label: 'Webhook secret',
                    status: stripeSettings?.webhook_secret_set ? 'success' : 'warning',
                    description: stripeSettings?.webhook_secret_set ? 'Configured' : 'Missing',
                  },
                ]}
              />
              {stripeSettings && (
                <div className="mt-4 text-xs text-app-muted-foreground flex flex-wrap gap-4">
                  {stripeSettings.source && (
                    <span>
                      Source: {stripeSettings.source === 'database' ? 'Admin override' : 'Environment variables'}
                    </span>
                  )}
                  {stripeSettings.updated_at && (
                    <span>Last updated: {new Date(stripeSettings.updated_at).toLocaleString()}</span>
                  )}
                </div>
              )}
            </>
          )}
        </div>

        {/* Monetization Guidance */}
        <div
          className="rounded-2xl border border-app-foreground/10 bg-gradient-to-br from-app-surface/80 via-app-surface/40 to-app-surface/90 p-6"
          data-testid="billing-guidance"
        >
          <div className="flex items-start gap-4">
            {stripeConfigured ? (
              <div className="p-3 rounded-xl bg-app-success/20">
                <CheckCircle className="h-6 w-6 text-app-success" />
              </div>
            ) : (
              <div className="p-3 rounded-xl bg-app-warning/20">
                <Info className="h-6 w-6 text-app-warning" />
              </div>
            )}
            <div className="flex-1">
              <h3 className="text-lg font-semibold text-app-foreground mb-2">
                {stripeConfigured
                  ? 'Payments are ready'
                  : stripePartial
                    ? 'Stripe partially configured'
                    : 'Set up Stripe to accept payments'}
              </h3>
              <p className="text-sm text-app-muted-foreground mb-4">
                {stripeConfigured
                  ? 'Your Stripe integration is fully configured. Customers can now make purchases through your landing page.'
                  : stripePartial
                    ? 'Some Stripe keys are missing. Complete the configuration to enable payment processing.'
                    : 'Configure your Stripe API keys to enable payment processing. You\'ll need your publishable key, secret key, and webhook secret from the Stripe dashboard.'}
              </p>
              {!stripeConfigured && (
                <div className="flex flex-wrap gap-3">
                  <Button
                    size="sm"
                    onClick={() => { navigate('/admin/billing'); }}
                    data-testid="billing-guidance-setup"
                  >
                    {stripePartial ? 'Complete setup' : 'Set up Stripe'}
                  </Button>
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() => window.open('https://dashboard.stripe.com/apikeys', '_blank', 'noopener,noreferrer')}
                  >
                    Open Stripe dashboard
                  </Button>
                </div>
              )}
            </div>
          </div>
        </div>
      </div>
    </AdminLayout>
  );
}

interface QuickFlowCardProps {
  title: string;
  description: string;
  icon: React.ElementType;
  iconBg: string;
  iconColor: string;
  onClick: () => void;
  testId: string;
  badge?: string;
}

function QuickFlowCard({
  title,
  description,
  icon: Icon,
  iconBg,
  iconColor,
  onClick,
  testId,
  badge,
}: QuickFlowCardProps) {
  return (
    <button
      type="button"
      onClick={onClick}
      className="group rounded-xl border border-app-foreground/10 bg-app-foreground/5 p-4 text-left hover:bg-app-foreground/10 transition-all"
      data-testid={testId}
    >
      <div className="flex items-center gap-3 mb-2">
        <div className={`p-2 rounded-lg ${iconBg}`}>
          <Icon className={`h-4 w-4 ${iconColor}`} />
        </div>
        <p className="font-semibold text-app-foreground">{title}</p>
        {badge && (
          <span className="text-[10px] text-app-muted-foreground uppercase">{badge}</span>
        )}
      </div>
      <p className="text-sm text-app-muted-foreground">{description}</p>
      <span className="mt-3 inline-flex items-center gap-1 text-xs font-semibold text-app-muted-foreground group-hover:translate-x-1 transition-transform">
        Go →
      </span>
    </button>
  );
}
