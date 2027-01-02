import { BarChart3, TrendingUp, Users, MousePointerClick, DownloadCloud, ArrowUpRight, ArrowDownRight, Minus } from "lucide-react";
import { AdminLayout } from "../components/AdminLayout";
import { PageHeader } from "../components/PageHeader";
import { RuntimeSignalStrip } from "../components/RuntimeSignalStrip";
import { LAYOUT } from "../config/layout.constants";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "../../../shared/ui/card";
import { Button } from "../../../shared/ui/button";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "../../../shared/ui/select";
import { ErrorBoundary } from "../../../shared/ui/ErrorBoundary";
import type { AnalyticsSummary, VariantStats } from "../../../shared/api";
import { useLandingVariant, type VariantResolution } from "../../../app/providers/useLandingVariant";
import { useAdminAnalytics } from "../hooks/useAdminAnalytics";
import { RESOLUTION_LABELS } from "../config/variant.constants";
import { TrafficAttributionSection } from "../components/TrafficAttributionSection";
import { buildDateRange } from "../controllers/analyticsController";

const getTrendIcon = (trend?: 'up' | 'down' | 'stable') => {
  if (trend === 'up') return <ArrowUpRight className="h-4 w-4 text-app-success" />;
  if (trend === 'down') return <ArrowDownRight className="h-4 w-4 text-app-danger" />;
  return <Minus className="h-4 w-4 text-app-muted-foreground" />;
};

const EMPTY_ANALYTICS_SUMMARY: AnalyticsSummary = {
  total_visitors: 0,
  total_downloads: 0,
  variant_stats: [],
  top_cta: 'N/A',
  top_cta_ctr: 0,
};

/**
 * Admin Analytics Dashboard - implements OT-P0-023 and OT-P0-024
 *
 * OT-P0-023: Analytics summary shows total visitors, conversion rate per variant, top CTAs by CTR
 * OT-P0-020: Admin analytics view filters stats by variant and time range
 * OT-P0-024: Variant detail page shows views, CTA clicks, conversions, conversion rate, basic trend
 *
 * [REQ:METRIC-SUMMARY] [REQ:METRIC-DETAIL] [REQ:METRIC-FILTER]
 */
export function AdminAnalytics() {
  const { variant: liveVariant, resolution: liveResolution, statusNote: liveStatusNote } = useLandingVariant();

  const {
    summary,
    variantDetails,
    selectedVariant,
    timeRange,
    selectedTimeRangeLabel,
    filtersChanged,
    selectedVariantName,
    bestVariantStat,
    weakestVariantStat,
    loading,
    error,
    fetchAnalytics,
    handleVariantChange,
    handleTimeRangeChange,
    handleResetFilters,
    navigateToHeroSection,
    navigateToVariantEditor,
    openVariantPreview,
  } = useAdminAnalytics();

  if (loading) {
    return (
      <AdminLayout>
        <div className="flex items-center justify-center min-h-[400px]">
          <p className="text-app-muted-foreground">Loading analytics...</p>
        </div>
      </AdminLayout>
    );
  }

  if (error) {
    return (
      <AdminLayout>
        <div className="rounded-xl border border-app-danger/20 bg-app-danger/10 p-4">
          <p className="text-app-danger">Error: {error}</p>
          <Button onClick={() => { void fetchAnalytics(); }} variant="outline" className="mt-4">
            Retry
          </Button>
        </div>
      </AdminLayout>
    );
  }

  const analyticsSummary = summary ?? EMPTY_ANALYTICS_SUMMARY;

  return (
    <AdminLayout maxWidth="wide">
      <div className={LAYOUT.pageSpacing}>
        <RuntimeSignalStrip mode="compact" />

        <PageHeader
          title="Analytics Dashboard"
          icon={TrendingUp}
          iconBgClass="bg-app-primary/10"
          iconColorClass="text-app-primary"
          testId="analytics-header"
          actions={
            <div className="flex gap-3" data-testid="analytics-filters">
              <Select value={timeRange} onValueChange={handleTimeRangeChange}>
                <SelectTrigger className={`w-[140px] ${LAYOUT.card.base}`} data-testid="analytics-time-range">
                  <SelectValue placeholder="Time range" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="1">Last 24 hours</SelectItem>
                  <SelectItem value="7">Last 7 days</SelectItem>
                  <SelectItem value="30">Last 30 days</SelectItem>
                  <SelectItem value="90">Last 90 days</SelectItem>
                </SelectContent>
              </Select>

              <Select value={selectedVariant} onValueChange={handleVariantChange}>
                <SelectTrigger className={`w-[160px] ${LAYOUT.card.base}`} data-testid="analytics-variant-filter">
                  <SelectValue placeholder="All variants" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">All variants</SelectItem>
                  {analyticsSummary.variant_stats.map((v) => (
                    <SelectItem key={v.variant_id} value={v.variant_slug}>
                      {v.variant_name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          }
        />

        <ErrorBoundary level="section" name="AnalyticsFocusBanner">
          <AnalyticsFocusBanner
            selectedVariantSlug={selectedVariant === 'all' ? null : selectedVariant}
            selectedVariantName={selectedVariantName}
            timeRangeLabel={selectedTimeRangeLabel}
            filtersChanged={filtersChanged}
            onResetFilters={filtersChanged ? handleResetFilters : undefined}
            onCustomizeVariant={selectedVariant !== 'all' ? () => { navigateToVariantEditor(selectedVariant); } : undefined}
            onPreviewVariant={selectedVariant !== 'all' ? () => { openVariantPreview(selectedVariant); } : undefined}
            liveVariant={liveVariant}
            liveResolution={liveResolution}
            liveStatusNote={liveStatusNote}
          />
        </ErrorBoundary>

        <ErrorBoundary level="section" name="AnalyticsShortcutsCard">
          <AnalyticsShortcutsCard
            liveVariant={liveVariant}
            liveResolution={liveResolution}
            liveStatusNote={liveStatusNote}
            onFocusLiveVariant={() => {
              if (liveVariant?.slug) {
                handleVariantChange(liveVariant.slug);
              }
            }}
            bestVariant={bestVariantStat}
            weakestVariant={weakestVariantStat}
            onFocusVariant={(slug) => { handleVariantChange(slug); }}
            onCustomizeVariant={(slug) => { navigateToVariantEditor(slug); }}
            timeRangeDays={parseInt(timeRange, 10)}
          />
        </ErrorBoundary>

        <ErrorBoundary level="section" name="TrafficAttributionSection">
          <TrafficAttributionSection range={buildDateRange(parseInt(timeRange, 10))} />
        </ErrorBoundary>

        {/* Summary cards - OT-P0-023 */}
        <div className="grid md:grid-cols-4 gap-6 mb-8">
          <Card className={LAYOUT.card.base} data-testid="analytics-total-visitors">
            <CardHeader className="flex flex-row items-center justify-between pb-2">
              <CardTitle className="text-sm font-medium text-app-muted-foreground">Total Visitors</CardTitle>
              <Users className="h-4 w-4 text-app-muted-foreground" />
            </CardHeader>
            <CardContent>
              <div className="text-3xl font-bold">{analyticsSummary.total_visitors.toLocaleString()}</div>
              <p className="text-xs text-app-muted-foreground mt-1">Unique visitors in selected period</p>
            </CardContent>
          </Card>

          <Card className={LAYOUT.card.base} data-testid="analytics-total-downloads">
            <CardHeader className="flex flex-row items-center justify-between pb-2">
              <CardTitle className="text-sm font-medium text-app-muted-foreground">Downloads</CardTitle>
              <DownloadCloud className="h-4 w-4 text-app-muted-foreground" />
            </CardHeader>
            <CardContent>
              <div className="text-3xl font-bold">
                {(analyticsSummary.total_downloads ?? 0).toLocaleString()}
              </div>
              <p className="text-xs text-app-muted-foreground mt-1">Verified download events</p>
            </CardContent>
          </Card>

          <Card className={LAYOUT.card.base} data-testid="analytics-conversion-rate">
            <CardHeader className="flex flex-row items-center justify-between pb-2">
              <CardTitle className="text-sm font-medium text-app-muted-foreground">Avg Conversion Rate</CardTitle>
              <TrendingUp className="h-4 w-4 text-app-muted-foreground" />
            </CardHeader>
            <CardContent>
              <div className="text-3xl font-bold">
                {(() => {
                  const stats = analyticsSummary.variant_stats;
                  if (stats.length === 0) return '0.00';
                  const avgRate = stats.reduce((sum, v) => sum + v.conversion_rate, 0) / stats.length;
                  return Number.isFinite(avgRate) ? avgRate.toFixed(2) : '0.00';
                })()}%
              </div>
              <p className="text-xs text-app-muted-foreground mt-1">Across all variants</p>
            </CardContent>
          </Card>

          <Card className={LAYOUT.card.base} data-testid="analytics-top-cta">
            <CardHeader className="flex flex-row items-center justify-between pb-2">
              <CardTitle className="text-sm font-medium text-app-muted-foreground">Top CTA</CardTitle>
              <MousePointerClick className="h-4 w-4 text-app-muted-foreground" />
            </CardHeader>
            <CardContent>
              <div className="text-2xl font-bold truncate">
                {analyticsSummary.top_cta ?? 'N/A'}
              </div>
              <p className="text-xs text-app-muted-foreground mt-1">
                {(analyticsSummary.top_cta_ctr ?? 0) > 0 ? `${(analyticsSummary.top_cta_ctr ?? 0).toFixed(1)}% CTR` : "No data yet"}
              </p>
            </CardContent>
          </Card>
        </div>

        {/* Variant performance table - OT-P0-024 */}
        <ErrorBoundary level="section" name="VariantPerformanceTable">
          <Card className={LAYOUT.card.base} data-testid="analytics-variant-performance">
            <CardHeader>
              <CardTitle>Variant Performance</CardTitle>
              <CardDescription className="text-app-muted-foreground">
                Compare conversion rates and metrics across all A/B test variants
              </CardDescription>
            </CardHeader>
            <CardContent>
              {analyticsSummary.variant_stats.length === 0 ? (
                <div className="text-center py-12 text-app-muted-foreground">
                  <BarChart3 className="h-12 w-12 mx-auto mb-4 opacity-50" />
                  <p>No variant data available yet</p>
                  <p className="text-sm mt-2">Create variants from the Customization section</p>
                </div>
              ) : (
                <div className="overflow-x-auto">
                  <table className="w-full">
                    <thead>
                      <tr className="border-b border-app-foreground/10 text-app-muted-foreground text-sm">
                        <th className="text-left py-3 px-4">Variant</th>
                        <th className="text-right py-3 px-4">Views</th>
                        <th className="text-right py-3 px-4">CTA Clicks</th>
                        <th className="text-right py-3 px-4">Conversions</th>
                        <th className="text-right py-3 px-4">Exposures</th>
                        <th className="text-right py-3 px-4">Downloads</th>
                        <th className="text-right py-3 px-4">Conv. Rate / exposure</th>
                        <th className="text-right py-3 px-4">Trend</th>
                        <th className="text-right py-3 px-4"></th>
                      </tr>
                    </thead>
                    <tbody>
                      {analyticsSummary.variant_stats.map((variant) => (
                        <tr
                          key={variant.variant_id}
                          className="border-b border-app-foreground/5 hover:bg-app-foreground/5 transition-colors"
                          data-testid={`analytics-variant-row-${String(variant.variant_id)}`}
                        >
                          <td className="py-4 px-4">
                            <div className="font-medium">{variant.variant_name}</div>
                            <div className="text-xs text-app-muted-foreground">{variant.variant_slug}</div>
                          </td>
                          <td className="text-right py-4 px-4">{variant.views.toLocaleString()}</td>
                          <td className="text-right py-4 px-4">{variant.cta_clicks.toLocaleString()}</td>
                          <td className="text-right py-4 px-4">{variant.conversions.toLocaleString()}</td>
                          <td className="text-right py-4 px-4">{(variant.exposures ?? 0).toLocaleString()}</td>
                          <td
                            className="text-right py-4 px-4"
                            data-testid={`analytics-downloads-${String(variant.variant_id)}`}
                          >
                            {variant.downloads.toLocaleString()}
                          </td>
                          <td className="text-right py-4 px-4">
                            <span className={variant.conversion_rate > 5 ? "text-app-success font-semibold" : "text-app-muted-foreground"}>
                              {variant.conversion_rate.toFixed(2)}%
                            </span>
                          </td>
                          <td className="text-right py-4 px-4">
                            <div className="flex items-center justify-end gap-1">
                              {getTrendIcon(variant.trend)}
                              <span className="text-sm capitalize">{variant.trend ?? 'stable'}</span>
                            </div>
                          </td>
                          <td className="text-right py-4 px-4">
                            <div className="flex flex-col items-end gap-1">
                              <Button
                                variant="ghost"
                                size="sm"
                                onClick={() => { handleVariantChange(variant.variant_slug); }}
                                data-testid={`analytics-view-details-${String(variant.variant_id)}`}
                              >
                                Details →
                              </Button>
                              <Button
                                variant="outline"
                                size="sm"
                                onClick={() => { navigateToVariantEditor(variant.variant_slug); }}
                                data-testid={`analytics-edit-${String(variant.variant_id)}`}
                              >
                                Customize
                              </Button>
                              <Button
                                variant="outline"
                                size="sm"
                                onClick={() => { navigateToHeroSection(variant.variant_slug); }}
                                data-testid={`analytics-edit-hero-${String(variant.variant_id)}`}
                              >
                                Edit hero
                              </Button>
                            </div>
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </CardContent>
          </Card>
        </ErrorBoundary>

        {/* Variant detail view - OT-P0-024 */}
        {selectedVariant !== "all" && variantDetails.length > 0 && (
          <ErrorBoundary level="section" name="VariantDetailView">
            <Card className={`mt-6 ${LAYOUT.card.base}`} data-testid="analytics-variant-detail">
              <CardHeader>
                <div className="flex items-center justify-between">
                  <div>
                    <CardTitle>Detailed Variant Stats</CardTitle>
                    <CardDescription className="text-app-muted-foreground">
                      In-depth metrics for {variantDetails[0]?.variant_name ?? selectedVariant}
                    </CardDescription>
                  </div>
                  <Button
                    variant="outline"
                    size="sm"
                    onClick={() => { handleVariantChange("all"); }}
                  >
                    Back to All Variants
                  </Button>
                </div>
              </CardHeader>
              <CardContent>
                <div className="grid md:grid-cols-5 gap-6">
                  <div className="p-4 rounded-lg bg-app-primary/10 border border-app-primary/20">
                    <div className="text-sm text-app-muted-foreground mb-1">Views</div>
                    <div className="text-2xl font-bold">{(variantDetails[0]?.views ?? 0).toLocaleString()}</div>
                  </div>
                  <div className="p-4 rounded-lg bg-app-accent/10 border border-app-accent/20">
                    <div className="text-sm text-app-muted-foreground mb-1">CTA Clicks</div>
                    <div className="text-2xl font-bold">{(variantDetails[0]?.cta_clicks ?? 0).toLocaleString()}</div>
                  </div>
                  <div className="p-4 rounded-lg bg-app-success/10 border border-app-success/20">
                    <div className="text-sm text-app-muted-foreground mb-1">Conversions</div>
                    <div className="text-2xl font-bold">{(variantDetails[0]?.conversions ?? 0).toLocaleString()}</div>
                  </div>
                  <div className="p-4 rounded-lg bg-app-warning/10 border border-app-warning/20">
                      <div className="text-sm text-app-muted-foreground mb-1">Conversion Rate / exposure</div>
                    <div className="text-2xl font-bold">{(variantDetails[0]?.conversion_rate ?? 0).toFixed(2)}%</div>
                  </div>
                  <div className="p-4 rounded-lg bg-app-success/10 border border-app-success/20">
                    <div className="text-sm text-app-muted-foreground mb-1">Downloads</div>
                    <div className="text-2xl font-bold">{(variantDetails[0]?.downloads ?? 0).toLocaleString()}</div>
                  </div>
                </div>

                <div className="mt-6 pt-6 border-t border-app-foreground/10">
                  <div className="text-sm text-app-muted-foreground mb-3">Performance Trend</div>
                  <div className="flex items-center gap-3">
                    {getTrendIcon(variantDetails[0]?.trend)}
                    <div>
                      <span className="text-lg font-medium capitalize">{variantDetails[0]?.trend ?? "stable"}</span>
                      <p className="text-xs text-app-muted-foreground mt-1">
                        Based on last {timeRange} {parseInt(timeRange, 10) === 1 ? 'day' : 'days'}
                      </p>
                    </div>
                  </div>
                  {variantDetails[0]?.avg_scroll_depth != null && (
                    <div className="mt-4 pt-4 border-t border-app-foreground/10">
                      <div className="text-sm text-app-muted-foreground mb-2">Average Scroll Depth</div>
                      <div className="text-lg font-medium">{((variantDetails[0].avg_scroll_depth ?? 0) * 100).toFixed(1)}%</div>
                    </div>
                  )}
                  <div className="mt-6 grid gap-3 md:grid-cols-2" data-testid="analytics-variant-actions">
                    <Button
                      variant="outline"
                      className="gap-2"
                      onClick={() => { navigateToVariantEditor(selectedVariant); }}
                    >
                      Edit {selectedVariantName ?? 'variant'}
                    </Button>
                    <Button
                      variant="outline"
                      className="gap-2"
                      onClick={() => { openVariantPreview(selectedVariant); }}
                    >
                      Preview pinned variant
                    </Button>
                  </div>
                  <div className="mt-3 flex justify-end">
                    <Button
                      size="sm"
                      variant="outline"
                      className="gap-2"
                      onClick={() => { navigateToHeroSection(selectedVariant); }}
                      data-testid="analytics-variant-edit-hero"
                    >
                      Jump to hero section
                    </Button>
                  </div>
                  <p className="text-xs text-app-muted-foreground mt-2">
                    Apply changes in Customization, then refresh this detail view to confirm the next experiment run.
                  </p>
                </div>
              </CardContent>
            </Card>
          </ErrorBoundary>
        )}
      </div>
    </AdminLayout>
  );
}

interface AnalyticsShortcutsCardProps {
  liveVariant: { slug: string; name?: string } | null;
  liveResolution: VariantResolution;
  liveStatusNote: string | null;
  onFocusLiveVariant: () => void;
  bestVariant: VariantStats | null;
  weakestVariant: VariantStats | null;
  onFocusVariant: (slug: string) => void;
  onCustomizeVariant: (slug: string) => void;
  timeRangeDays: number;
}

interface AnalyticsFocusBannerProps {
  selectedVariantSlug: string | null;
  selectedVariantName: string | null;
  timeRangeLabel: string;
  filtersChanged: boolean;
  onResetFilters?: () => void;
  onCustomizeVariant?: () => void;
  onPreviewVariant?: () => void;
  liveVariant: { slug: string; name?: string } | null;
  liveResolution: VariantResolution;
  liveStatusNote: string | null;
}

function AnalyticsFocusBanner({
  selectedVariantSlug,
  selectedVariantName,
  timeRangeLabel,
  filtersChanged,
  onResetFilters,
  onCustomizeVariant,
  onPreviewVariant,
  liveVariant,
  liveResolution,
  liveStatusNote,
}: AnalyticsFocusBannerProps) {
  const focusHeading = selectedVariantSlug
    ? `Analyzing ${selectedVariantName ?? selectedVariantSlug}`
    : 'Analyzing all variants';
  const runtimeVariantLabel = liveVariant?.name ?? liveVariant?.slug ?? 'runtime variant not resolved yet';
  const resolutionLabel = RESOLUTION_LABELS[liveResolution];
  let runtimeMessage = liveVariant?.slug
    ? `Live runtime is serving ${runtimeVariantLabel} via ${resolutionLabel}.`
    : 'Live runtime has not selected a variant yet.';

  if (selectedVariantSlug && liveVariant?.slug && liveVariant.slug !== selectedVariantSlug) {
    runtimeMessage += ` You are exploring ${selectedVariantName ?? selectedVariantSlug} while visitors currently see ${runtimeVariantLabel}. Use this to compare performance.`;
  }

  if (selectedVariantSlug && liveVariant?.slug && liveVariant.slug === selectedVariantSlug) {
    runtimeMessage += ' This matches the variant currently in rotation.';
  }

  if (liveStatusNote) {
    runtimeMessage += ` ${liveStatusNote}`;
  }

  return (
      <Card className={`mb-6 ${LAYOUT.card.base}`} data-testid="analytics-focus-banner">
      <CardContent className="flex flex-col gap-4 md:flex-row md:items-center md:justify-between">
        <div>
          <p className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">Current view</p>
          <h2 className="text-xl font-semibold text-app-foreground mt-2">{focusHeading}</h2>
          <p className="text-sm text-app-muted-foreground">Time range: {timeRangeLabel}</p>
          <p className="text-xs text-app-muted-foreground mt-2">{runtimeMessage}</p>
        </div>
        <div className="flex flex-wrap gap-2">
          {onResetFilters && filtersChanged && (
            <Button size="sm" variant="outline" onClick={onResetFilters} data-testid="analytics-reset-filters">
              Reset filters
            </Button>
          )}
          {onCustomizeVariant && selectedVariantSlug && (
            <Button size="sm" onClick={onCustomizeVariant} data-testid="analytics-focus-customize">
              Customize variant
            </Button>
          )}
          {onPreviewVariant && selectedVariantSlug && (
            <Button size="sm" variant="outline" onClick={onPreviewVariant} data-testid="analytics-focus-preview">
              Preview
            </Button>
          )}
        </div>
      </CardContent>
    </Card>
  );
}

function AnalyticsShortcutsCard({
  liveVariant,
  liveResolution,
  liveStatusNote,
  onFocusLiveVariant,
  bestVariant,
  weakestVariant,
  onFocusVariant,
  onCustomizeVariant,
  timeRangeDays,
}: AnalyticsShortcutsCardProps) {
  if (!liveVariant && !bestVariant && !weakestVariant) {
    return null;
  }
  const bestIsWeakest = Boolean(bestVariant && weakestVariant && bestVariant.variant_slug === weakestVariant.variant_slug);
  const showNeedsAttention = weakestVariant && !bestIsWeakest;

  return (
    <Card className={`mb-8 ${LAYOUT.card.base}`} data-testid="analytics-shortcuts">
      <CardHeader>
        <CardTitle>Experience Shortcuts</CardTitle>
        <CardDescription className="text-app-muted-foreground">
          Jump from observed traffic to the right optimization workflow in a single click.
        </CardDescription>
      </CardHeader>
      <CardContent>
        <div className="grid gap-4 md:grid-cols-3">
          <div className="rounded-xl border border-app-foreground/10 bg-app-surface/40 p-4 space-y-2">
            <p className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">Live traffic</p>
            {liveVariant ? (
              <>
                <p className="text-xl font-semibold text-app-foreground">{liveVariant.name ?? liveVariant.slug}</p>
                <p className="text-xs text-app-muted-foreground">Source: {RESOLUTION_LABELS[liveResolution]}</p>
                {liveStatusNote && <p className="text-xs text-app-muted-foreground">{liveStatusNote}</p>}
                <Button
                  size="sm"
                  variant="outline"
                  className="mt-2"
                  onClick={onFocusLiveVariant}
                >
                  Focus analytics
                </Button>
              </>
            ) : (
              <p className="text-sm text-app-muted-foreground">Landing runtime hasn't selected a variant yet.</p>
            )}
          </div>

          <div className="rounded-xl border border-app-foreground/10 bg-app-surface/40 p-4 space-y-2">
            <p className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">Top performer</p>
            {bestVariant ? (
              <>
                <p className="text-xl font-semibold text-app-foreground">{bestVariant.variant_name}</p>
                <p className="text-3xl font-bold text-app-success">{bestVariant.conversion_rate.toFixed(2)}%</p>
                <p className="text-xs text-app-muted-foreground">Last {timeRangeDays} day{timeRangeDays === 1 ? '' : 's'}</p>
                <div className="flex gap-2 mt-2">
                  <Button size="sm" onClick={() => { onFocusVariant(bestVariant.variant_slug); }}>
                    View breakdown
                  </Button>
                  <Button size="sm" variant="outline" onClick={() => { onCustomizeVariant(bestVariant.variant_slug); }}>
                    Tune messaging
                  </Button>
                </div>
              </>
            ) : (
              <p className="text-sm text-app-muted-foreground">Collect events to identify a leading variant.</p>
            )}
          </div>

          <div className="rounded-xl border border-app-foreground/10 bg-app-surface/40 p-4 space-y-2">
            <p className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">Needs attention</p>
            {showNeedsAttention ? (
              <>
                <p className="text-xl font-semibold text-app-foreground">{weakestVariant.variant_name}</p>
                <p className="text-3xl font-bold text-app-danger">{weakestVariant.conversion_rate.toFixed(2)}%</p>
                <p className="text-xs text-app-muted-foreground">Slowest performer right now</p>
                <div className="flex gap-2 mt-2">
                  <Button size="sm" onClick={() => { onFocusVariant(weakestVariant.variant_slug); }}>
                    Inspect metrics
                  </Button>
                  <Button size="sm" variant="outline" onClick={() => { onCustomizeVariant(weakestVariant.variant_slug); }}>
                    Edit variant
                  </Button>
                </div>
              </>
            ) : (
              <p className="text-sm text-app-muted-foreground">No variant stands out as underperforming yet.</p>
            )}
          </div>
        </div>
      </CardContent>
    </Card>
  );
}
