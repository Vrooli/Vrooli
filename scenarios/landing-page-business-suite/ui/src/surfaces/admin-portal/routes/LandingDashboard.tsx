import { useNavigate } from 'react-router-dom';
import { AdminLayout } from '../components/AdminLayout';
import { Progress } from '@vrooli/react-component-library/Progress/1';
import '../presentation/admin-progress.css';
import { PageHeader } from '../components/PageHeader';
import { Button } from '../../../shared/ui/button';
import {
  Palette,
  BarChart3,
  Settings2,
  Bot,
  ExternalLink,
  RefreshCw,
  AlertTriangle,
  Gauge,
  Activity,
  History,
} from 'lucide-react';
import { LAYOUT } from '../config/layout.constants';
import { useLandingVariant } from '../../../app/providers/useLandingVariant';
import { useAdminHome } from '../hooks/useAdminHome';
import { RESOLUTION_LABELS } from '../config/variant.constants';
import { describeWeightStatus } from '../services/adminHome.service';
import { AdminStatusGrid } from '../components/AdminStatusGrid';

/**
 * Landing Dashboard - Entry point for landing page management
 *
 * Provides quick flows, stats, and navigation for:
 * - Customization (variant management, A/B testing)
 * - Analytics (conversion metrics)
 * - Branding (site identity, SEO)
 * - Agent (AI-powered improvements)
 */
export function LandingDashboard() {
  const navigate = useNavigate();
  const {
    variant: liveVariant,
    resolution: liveResolution,
  } = useLandingVariant();

  const {
    experience,
    healthSnapshot,
    healthLoading,
    healthError,
    healthMetricsDegraded,
    refreshHealthSnapshot,
    brandingHealth,
    brandingLoading,
  } = useAdminHome();

  const resumeVariant = experience?.lastVariant;
  const resumeAnalytics = experience?.lastAnalytics;

  const handleResumeVariant = () => {
    if (!resumeVariant) return;
    const path =
      resumeVariant.surface === 'section'
        ? `/admin/presentation/${encodeURIComponent(resumeVariant.slug)}`
        : `/admin/customization/variants/${encodeURIComponent(resumeVariant.slug)}`;
    navigate(path);
  };

  const handleResumeAnalytics = () => {
    if (!resumeAnalytics) return;
    const params = new URLSearchParams();
    if (resumeAnalytics.variantSlug) {
      params.set('variant', resumeAnalytics.variantSlug);
    }
    if (resumeAnalytics.timeRangeDays && resumeAnalytics.timeRangeDays !== 7) {
      params.set('range', String(resumeAnalytics.timeRangeDays));
    }
    const query = params.toString() ? `?${params.toString()}` : '';
    navigate(`/admin/analytics${query}`);
  };

  const previewPublicLanding = () => {
    window.open('/', '_blank', 'noopener,noreferrer');
  };

  const runtimeLabel =
    liveVariant?.name ?? liveVariant?.slug ?? 'Variant not resolved';
  const resolutionLabel =
    RESOLUTION_LABELS[liveResolution];

  return (
    <AdminLayout maxWidth="wide">
      <div className={LAYOUT.sectionSpacing}>
        <PageHeader
          title="Landing Dashboard"
          icon={Palette}
          iconBgClass="bg-app-accent/10"
          iconColorClass="text-app-accent"
          testId="landing-dashboard-header"
        />

        {/* Quick Flows */}
        <div className="mb-8" data-testid="landing-quick-flows">
          <p className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground mb-4">
            Quick flows
          </p>
          <div className="grid gap-4 md:grid-cols-2 lg:grid-cols-4">
            <QuickFlowCard
              title="Edit variants"
              description="Manage A/B test variants, sections, and weights"
              icon={Palette}
              iconBg="bg-app-accent/20"
              iconColor="text-app-accent"
              onClick={() => { navigate('/admin/customization'); }}
              testId="flow-customization"
            />
            <QuickFlowCard
              title="Check analytics"
              description="View conversion rates and performance metrics"
              icon={BarChart3}
              iconBg="bg-app-primary/20"
              iconColor="text-app-primary"
              onClick={() => { navigate('/admin/analytics'); }}
              testId="flow-analytics"
            />
            <QuickFlowCard
              title="Update branding"
              description="Configure logo, colors, SEO, and site identity"
              icon={Settings2}
              iconBg="bg-app-success/20"
              iconColor="text-app-success"
              onClick={() => { navigate('/admin/branding'); }}
              testId="flow-branding"
            />
            <QuickFlowCard
              title="Trigger agent"
              description="Use AI to improve landing page content"
              icon={Bot}
              iconBg="bg-app-warning/20"
              iconColor="text-app-warning"
              onClick={() => { navigate('/admin/customization/agent'); }}
              testId="flow-agent"
            />
          </div>
        </div>

        {/* Experience Health */}
        <div
          className="mb-8 rounded-2xl border border-app-foreground/10 bg-app-foreground/5 p-6"
          data-testid="landing-health"
        >
          <div className="flex flex-col gap-3 md:flex-row md:items-center md:justify-between mb-6">
            <div>
              <p className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">
                Experience health
              </p>
              <h2 className="text-xl font-semibold text-app-foreground mt-1">
                Variant status and traffic allocation
              </h2>
            </div>
            <div className="flex gap-2">
              <Button
                size="sm"
                variant="outline"
                onClick={previewPublicLanding}
                className="gap-2"
              >
                <ExternalLink className="h-4 w-4" />
                Preview
              </Button>
              <Button
                size="sm"
                variant="outline"
                onClick={() => { void refreshHealthSnapshot(); }}
                className="gap-2"
                data-testid="landing-health-refresh"
              >
                <RefreshCw className="h-4 w-4" />
                Refresh
              </Button>
            </div>
          </div>

          {healthLoading ? (
            <div className="grid gap-4 md:grid-cols-4">
              {[0, 1, 2, 3].map((i) => (
                <div
                  key={i}
                  className="h-20 rounded-xl bg-app-foreground/5 animate-pulse"
                />
              ))}
            </div>
          ) : healthError ? (
            <div className="rounded-xl border border-app-danger/30 bg-app-danger/10 px-4 py-3 text-sm text-app-danger flex items-center gap-3">
              <AlertTriangle className="h-4 w-4" />
              <span>{healthError}</span>
              <Button size="sm" variant="ghost" onClick={() => { void refreshHealthSnapshot(); }}>
                Retry
              </Button>
            </div>
          ) : healthSnapshot ? (
            <>
              {healthMetricsDegraded && (
                <div className="mb-4 rounded-xl border border-app-warning/30 bg-app-warning/10 px-4 py-3 text-sm text-app-warning flex items-center gap-2">
                  <AlertTriangle className="h-4 w-4" />
                  Analytics data partially unavailable. Variant status is still
                  accurate.
                </div>
              )}
              <div
                className="grid gap-4 text-center md:grid-cols-4 mb-6"
                data-testid="landing-health-stats"
              >
                <div className="rounded-xl border border-app-foreground/10 bg-app-surface/40 p-4">
                  <p className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">
                    Active variants
                  </p>
                  <p className="text-3xl font-semibold text-app-foreground mt-2">
                    {healthSnapshot.activeCount}
                  </p>
                </div>
                <div className="rounded-xl border border-app-foreground/10 bg-app-surface/40 p-4">
                  <p className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">
                    Needs attention
                  </p>
                  <p
                    className={`text-3xl font-semibold mt-2 ${
                      healthSnapshot.attentionCount > 0
                        ? 'text-app-warning'
                        : 'text-app-muted-foreground'
                    }`}
                  >
                    {healthSnapshot.attentionCount}
                  </p>
                </div>
                <div className="rounded-xl border border-app-foreground/10 bg-app-surface/40 p-4">
                  <p className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">
                    Traffic assigned
                  </p>
                  <p className="text-3xl font-semibold text-app-foreground mt-2">
                    {Math.max(0, Math.round(healthSnapshot.totalWeight))}%
                  </p>
                </div>
                <div className="rounded-xl border border-app-foreground/10 bg-app-surface/40 p-4">
                  <p className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">
                    Live variant
                  </p>
                  <p className="text-lg font-semibold text-app-foreground mt-2 truncate">
                    {runtimeLabel}
                  </p>
                  <p className="text-xs text-app-muted-foreground">{resolutionLabel}</p>
                </div>
              </div>

              {/* Traffic allocation bar */}
              <div className="rounded-xl border border-app-foreground/10 bg-app-surface/40 p-4">
                <div className="flex items-center gap-3 mb-3">
                  <Gauge className="h-5 w-5 text-app-primary" />
                  <span className="font-semibold text-app-foreground">
                    Traffic allocation
                  </span>
                </div>
                <Progress
                  className={`admin-progress mb-2 ${healthSnapshot.weightStatus === 'balanced' ? 'admin-progress--success' : 'admin-progress--warning'}`}
                  label="Traffic allocation"
                  value={Math.max(0, Math.min(100, healthSnapshot.totalWeight))}
                  showValue={false}
                  size="md"
                />
                <p className="text-sm text-app-muted-foreground">
                  {describeWeightStatus(
                    healthSnapshot.weightStatus,
                    healthSnapshot.totalWeight,
                    healthSnapshot.activeCount
                  )}
                </p>
              </div>
            </>
          ) : null}
        </div>

        {/* Branding Health */}
        <div
          className="mb-8 rounded-2xl border border-app-foreground/10 bg-app-foreground/5 p-6"
          data-testid="landing-branding-health"
        >
          <div className="flex flex-col gap-3 md:flex-row md:items-center md:justify-between mb-4">
            <div>
              <p className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">
                Branding status
              </p>
              <h2 className="text-xl font-semibold text-app-foreground mt-1">
                Site identity and SEO configuration
              </h2>
            </div>
            <Button size="sm" onClick={() => { navigate('/admin/branding'); }}>
              Configure branding
            </Button>
          </div>

          {brandingLoading ? (
            <div className="h-16 rounded-xl bg-app-foreground/5 animate-pulse" />
          ) : brandingHealth ? (
            <AdminStatusGrid
              columns={4}
              items={[
                {
                  label: 'Identity',
                  status: brandingHealth.hasIdentity ? 'success' : 'warning',
                  description: brandingHealth.hasIdentity
                    ? 'Configured'
                    : 'Missing',
                },
                {
                  label: 'Favicon',
                  status: brandingHealth.hasFavicon ? 'success' : 'warning',
                  description: brandingHealth.hasFavicon
                    ? 'Configured'
                    : 'Missing',
                },
                {
                  label: 'SEO',
                  status: brandingHealth.hasSeo ? 'success' : 'warning',
                  description: brandingHealth.hasSeo ? 'Configured' : 'Missing',
                },
                {
                  label: 'OG Image',
                  status: brandingHealth.hasOgImage ? 'success' : 'warning',
                  description: brandingHealth.hasOgImage
                    ? 'Configured'
                    : 'Missing',
                },
              ]}
            />
          ) : (
            <p className="text-sm text-app-muted-foreground">
              Unable to load branding status
            </p>
          )}
        </div>

        {/* Resume Panel */}
        {(resumeVariant || resumeAnalytics) && (
          <div className="space-y-4" data-testid="landing-resume-panel">
            <p className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">
              Continue where you left off
            </p>
            <div className="grid gap-4 md:grid-cols-2">
              {resumeVariant && (
                <div className="rounded-2xl border border-app-foreground/10 bg-app-foreground/5 p-5">
                  <div className="flex items-center gap-3 mb-3">
                    <div className="p-2 rounded-xl bg-app-accent/15">
                      <History className="h-5 w-5 text-app-accent" />
                    </div>
                    <div>
                      <p className="text-sm text-app-muted-foreground">
                        Last customization
                      </p>
                      <p className="text-lg font-semibold">
                        {resumeVariant.name ?? resumeVariant.slug}
                        {resumeVariant.surface === 'section' &&
                          resumeVariant.sectionType && (
                            <span className="text-sm font-normal text-app-muted-foreground">
                              {' '}
                              · {resumeVariant.sectionType}
                            </span>
                          )}
                      </p>
                    </div>
                  </div>
                  <Button
                    onClick={handleResumeVariant}
                    className="w-full gap-2"
                    data-testid="landing-resume-customization"
                  >
                    Return to{' '}
                    {resumeVariant.surface === 'section' ? 'Section' : 'Variant'}
                  </Button>
                </div>
              )}

              {resumeAnalytics && (
                <div className="rounded-2xl border border-app-foreground/10 bg-app-foreground/5 p-5">
                  <div className="flex items-center gap-3 mb-3">
                    <div className="p-2 rounded-xl bg-app-primary/15">
                      <Activity className="h-5 w-5 text-app-primary" />
                    </div>
                    <div>
                      <p className="text-sm text-app-muted-foreground">
                        Last analytics view
                      </p>
                      <p className="text-lg font-semibold">
                        {resumeAnalytics.variantName ??
                          resumeAnalytics.variantSlug ??
                          'All variants'}
                      </p>
                    </div>
                  </div>
                  <p className="text-sm text-app-muted-foreground mb-4">
                    Showing last {resumeAnalytics.timeRangeDays} day
                    {resumeAnalytics.timeRangeDays === 1 ? '' : 's'} window.
                  </p>
                  <Button
                    onClick={handleResumeAnalytics}
                    variant="outline"
                    className="w-full gap-2"
                    data-testid="landing-resume-analytics"
                  >
                    Reopen Analytics
                  </Button>
                </div>
              )}
            </div>
          </div>
        )}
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
      className="group rounded-xl border border-app-foreground/10 bg-app-foreground/5 p-4 text-left hover:bg-app-foreground/10 transition-all"
      data-testid={testId}
    >
      <div className="flex items-center gap-3 mb-2">
        <div className={`p-2 rounded-lg ${iconBg}`}>
          <Icon className={`h-4 w-4 ${iconColor}`} />
        </div>
        <p className="font-semibold text-app-foreground">{title}</p>
      </div>
      <p className="text-sm text-app-muted-foreground">{description}</p>
      <span className="mt-3 inline-flex items-center gap-1 text-xs font-semibold text-app-muted-foreground group-hover:translate-x-1 transition-transform">
        Go →
      </span>
    </button>
  );
}
