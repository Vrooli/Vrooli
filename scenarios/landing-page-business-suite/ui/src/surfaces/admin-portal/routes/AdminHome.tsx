import { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { AdminLayout } from '../components/AdminLayout';
import { PageHeader } from '../components/PageHeader';
import { Button } from '../../../shared/ui/button';
import {
  AlertTriangle,
  AppWindow,
  ChevronDown,
  CreditCard,
  ExternalLink,
  Home,
  Palette,
  RefreshCw,
  Users,
} from 'lucide-react';
import { LAYOUT } from '../config/layout.constants';
import { useLandingVariant } from '../../../app/providers/useLandingVariant';
import { useAdminHome } from '../hooks/useAdminHome';
import { isStripeFullyConfigured } from '../services/billing.service';

/**
 * Admin home page - simplified dashboard with quick navigation to section dashboards
 *
 * Provides:
 * - Quick flow cards (one per dropdown group)
 * - Compact stats bar
 * - Collapsible danger zone for reset
 */
export function AdminHome() {
  const navigate = useNavigate();
  const { variant: liveVariant } = useLandingVariant();

  const {
    healthSnapshot,
    healthLoading,
    stripeSettings,
    stripeLoading,
    emailReadiness,
    emailReadinessLoading,
    deliveryReport,
    resettingDemoData,
    resetMessage,
    resetError,
    showResetConfirm,
    setShowResetConfirm,
    handleResetDemoData,
  } = useAdminHome();

  const [dangerExpanded, setDangerExpanded] = useState(false);

  const previewPublicLanding = () => {
    window.open('/', '_blank', 'noopener,noreferrer');
  };

  // Compute quick stats
  const activeVariants = healthLoading ? '...' : (healthSnapshot?.activeCount ?? 0);
  const trafficAllocated = healthLoading ? '...' : `${String(Math.max(0, Math.round(healthSnapshot?.totalWeight ?? 0)))}%`;
  const stripeConfigured = stripeLoading
    ? '...'
    : isStripeFullyConfigured(stripeSettings)
      ? 'Yes'
      : 'No';
  const liveVariantName = liveVariant?.name ?? liveVariant?.slug ?? 'None';

  return (
    <AdminLayout maxWidth="wide">
      <div className={LAYOUT.sectionSpacing}>
        <PageHeader
          title="Landing Page Business Suite Admin"
          icon={Home}
          iconBgClass="bg-app-surface/10"
          iconColorClass="text-app-muted-foreground"
          testId="admin-home-header"
        />

        {/* Purpose Statement */}
        <div className="mb-8 rounded-2xl border border-app-foreground/10 bg-gradient-to-br from-app-surface/80 via-app-surface/40 to-app-surface/90 p-6" data-testid="admin-purpose">
          <div className="flex flex-col md:flex-row md:items-center md:justify-between gap-4">
            <div>
              <h2 className="text-xl font-semibold text-app-foreground mb-2">
                Manage your landing page and business
              </h2>
              <p className="text-app-muted-foreground text-sm">
                Use the section dashboards below to customize your landing page, configure payments, manage apps, and engage with users.
              </p>
            </div>
            <Button
              variant="outline"
              onClick={previewPublicLanding}
              className="gap-2 shrink-0"
              data-testid="admin-preview-landing"
            >
              <ExternalLink className="h-4 w-4" />
              Preview landing
            </Button>
          </div>
        </div>

        <section className="mb-8 rounded-2xl border border-app-foreground/10 bg-app-foreground/5 p-5" aria-label="Sign-in email readiness" data-testid="admin-email-readiness">
          <div className="flex items-center justify-between gap-4">
            <div><h2 className="text-lg font-semibold text-app-foreground">Sign-in email readiness</h2><p className="text-sm text-app-muted-foreground">Read-only DNS and webhook checks</p></div>
            <span className="text-xs text-app-muted-foreground">{emailReadinessLoading ? 'Checking…' : `${emailReadiness?.Providers.filter((check) => check.Status === 'pass').length ?? 0} providers authorized`}</span>
          </div>
          {!emailReadinessLoading && <div className="mt-4 flex flex-wrap gap-2">{emailReadiness?.Providers.map((check) => <span key={check.Provider} className={`rounded-full px-3 py-1 text-xs ${check.Status === 'pass' ? 'bg-app-success/20 text-app-success' : check.Status === 'warn' ? 'bg-app-warning/20 text-app-warning' : 'bg-app-danger/20 text-app-danger'}`}>{check.Provider}: {check.Status}</span>)}</div>}
          {deliveryReport?.delivery_24h && <>
            <dl className="mt-4 grid grid-cols-2 gap-3 text-sm md:grid-cols-6">{(['sent', 'failed', 'delivered', 'bounced', 'deferred', 'dropped'] as const).map((key) => <div key={key}><dt className="text-app-muted-foreground">{key}</dt><dd className="text-lg font-semibold text-app-foreground">{deliveryReport.delivery_24h?.[key] ?? 0}</dd></div>)}</dl>
            <dl className="mt-4 grid gap-2 text-sm text-app-muted-foreground md:grid-cols-2">
              <div><dt className="text-app-muted-foreground">Last webhook event</dt><dd>{deliveryReport.delivery_24h.last_webhook_event ? new Date(deliveryReport.delivery_24h.last_webhook_event).toLocaleString() : 'None recorded'}</dd></div>
              <div><dt className="text-app-muted-foreground">Last delivery error</dt><dd>{deliveryReport.delivery_24h.last_error || 'None recorded'}</dd></div>
            </dl>
            {deliveryReport.outbox && <div className="mt-4 text-sm text-app-muted-foreground"><span className="text-app-muted-foreground">Outbox:</span>{Object.entries(deliveryReport.outbox).map(([status, count]) => <span key={status} className="ml-3">{status} {count}</span>)}</div>}
          </>}
        </section>

        {/* Quick Flows - One per dropdown group */}
        <div className="mb-8" data-testid="admin-quick-flows">
          <p className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground mb-4">
            Quick navigation
          </p>
          <div className="grid gap-4 md:grid-cols-2 lg:grid-cols-4">
            <QuickFlowCard
              title="Landing"
              description="Customize variants, analytics, branding, and AI improvements"
              icon={Palette}
              iconBg="bg-app-accent/20"
              iconColor="text-app-accent"
              onClick={() => { navigate('/admin/landing'); }}
              testId="flow-landing"
            />
            <QuickFlowCard
              title="Billing"
              description="Configure Stripe, manage plans, and set up AI keys"
              icon={CreditCard}
              iconBg="bg-app-warning/20"
              iconColor="text-app-warning"
              onClick={() => { navigate('/admin/billing-home'); }}
              testId="flow-billing"
            />
            <QuickFlowCard
              title="Apps"
              description="Set up downloads, monitor usage, and configure limits"
              icon={AppWindow}
              iconBg="bg-app-primary/20"
              iconColor="text-app-primary"
              onClick={() => { navigate('/admin/apps'); }}
              testId="flow-apps"
            />
            <QuickFlowCard
              title="Users"
              description="Manage accounts, triage feedback, and handle waitlist"
              icon={Users}
              iconBg="bg-app-success/20"
              iconColor="text-app-success"
              onClick={() => { navigate('/admin/users'); }}
              testId="flow-users"
            />
          </div>
        </div>

        {/* Compact Stats Bar */}
        <div
          className="mb-8 rounded-2xl border border-app-foreground/10 bg-app-foreground/5 p-4"
          data-testid="admin-stats-bar"
        >
          <div className="grid gap-4 text-center md:grid-cols-4">
            <div>
              <p className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">
                Active variants
              </p>
              <p className="text-2xl font-semibold text-app-foreground mt-1">
                {activeVariants}
              </p>
            </div>
            <div>
              <p className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">
                Traffic allocated
              </p>
              <p className="text-2xl font-semibold text-app-foreground mt-1">
                {trafficAllocated}
              </p>
            </div>
            <div>
              <p className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">
                Stripe configured
              </p>
              <p className={`text-2xl font-semibold mt-1 ${stripeConfigured === 'Yes' ? 'text-app-success' : stripeConfigured === 'No' ? 'text-app-warning' : 'text-app-foreground'}`}>
                {stripeConfigured}
              </p>
            </div>
            <div>
              <p className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">
                Live variant
              </p>
              <p className="text-lg font-semibold text-app-foreground mt-1 truncate" title={liveVariantName}>
                {liveVariantName}
              </p>
            </div>
          </div>
        </div>

        {/* Collapsible Danger Zone */}
        <div
          className="rounded-2xl border border-app-danger/30 bg-app-danger/5"
          data-testid="admin-danger-zone"
        >
          <button
            type="button"
            onClick={() => { setDangerExpanded(!dangerExpanded); }}
            className="w-full p-4 flex items-center justify-between text-left hover:bg-app-danger/10 transition-colors rounded-2xl"
            data-testid="admin-danger-toggle"
          >
            <div className="flex items-center gap-3">
              <AlertTriangle className="h-5 w-5 text-app-danger" />
              <div>
                <h3 className="font-semibold text-app-foreground">Danger Zone</h3>
                <p className="text-sm text-app-danger/60">Reset to template defaults</p>
              </div>
            </div>
            <ChevronDown className={`h-5 w-5 text-app-danger transition-transform ${dangerExpanded ? 'rotate-180' : ''}`} />
          </button>

          {dangerExpanded && (
            <div className="px-4 pb-4 pt-2 border-t border-app-danger/20">
              <p className="text-sm text-app-danger/80 mb-4">
                Re-seed all landing page content from the fallback template. Use this to apply updated template content or restore defaults.
              </p>

              {resetError && (
                <p className="mb-3 text-sm text-app-danger" data-testid="admin-reset-error">{resetError}</p>
              )}
              {resetMessage && (
                <p className="mb-3 text-sm text-app-success" data-testid="admin-reset-success">{resetMessage}</p>
              )}

              {!showResetConfirm ? (
                <Button
                  variant="outline"
                  className="gap-2 border-app-danger/50 text-app-danger hover:bg-app-danger/10"
                  onClick={() => { setShowResetConfirm(true); }}
                  disabled={resettingDemoData}
                  data-testid="admin-reset-demo-btn"
                >
                  <RefreshCw className={`h-4 w-4 ${resettingDemoData ? 'animate-spin' : ''}`} />
                  {resettingDemoData ? 'Resetting...' : 'Reset demo data'}
                </Button>
              ) : (
                <div className="rounded-xl border border-app-danger/50 bg-app-danger/10 p-4 space-y-4" data-testid="admin-reset-confirm-dialog">
                  <div className="flex items-start gap-3">
                    <AlertTriangle className="h-5 w-5 text-app-danger mt-0.5 flex-shrink-0" />
                    <div className="space-y-2">
                      <p className="font-semibold text-app-danger">Are you sure you want to reset?</p>
                      <p className="text-sm text-app-danger/80">This action will permanently delete:</p>
                      <ul className="text-sm text-app-danger/80 list-disc list-inside space-y-1">
                        <li>All variant customizations</li>
                        <li>All section content edits</li>
                        <li>Download app configurations</li>
                        <li>Bundle pricing settings</li>
                      </ul>
                      <p className="text-sm text-app-danger/80 font-medium">
                        Data will be replaced with the current template fallback. This cannot be undone.
                      </p>
                    </div>
                  </div>
                  <div className="flex flex-wrap gap-3">
                    <Button
                      variant="outline"
                      className="gap-2"
                      onClick={() => { setShowResetConfirm(false); }}
                      disabled={resettingDemoData}
                    >
                      Cancel
                    </Button>
                    <Button
                      className="gap-2 bg-app-danger hover:bg-app-danger text-app-foreground"
                      onClick={() => { void handleResetDemoData(); }}
                      disabled={resettingDemoData}
                      data-testid="admin-reset-confirm-btn"
                    >
                      <RefreshCw className={`h-4 w-4 ${resettingDemoData ? 'animate-spin' : ''}`} />
                      {resettingDemoData ? 'Resetting...' : 'Yes, reset everything'}
                    </Button>
                  </div>
                </div>
              )}
            </div>
          )}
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
}

function QuickFlowCard({
  title,
  description,
  icon: Icon,
  iconBg,
  iconColor,
  onClick,
  testId,
}: QuickFlowCardProps) {
  return (
    <button
      type="button"
      onClick={onClick}
      className="group rounded-xl border border-app-foreground/10 bg-app-foreground/5 p-5 text-left hover:bg-app-foreground/10 transition-all"
      data-testid={testId}
    >
      <div className="flex items-center gap-3 mb-3">
        <div className={`p-3 rounded-xl ${iconBg}`}>
          <Icon className={`h-6 w-6 ${iconColor}`} />
        </div>
        <h3 className="text-xl font-semibold text-app-foreground">{title}</h3>
      </div>
      <p className="text-sm text-app-muted-foreground mb-3">{description}</p>
      <span className="inline-flex items-center gap-1 text-sm font-semibold text-app-muted-foreground group-hover:translate-x-1 transition-transform">
        Open dashboard →
      </span>
    </button>
  );
}
