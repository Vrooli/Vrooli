import { type CSSProperties } from 'react';
import { Plus, Edit, Archive, Trash2, Sparkles, Eye, AlertTriangle, ArrowUpRight, ArrowDownRight, Minus, Search, Palette } from 'lucide-react';
import { AdminLayout } from '../components/AdminLayout';
import { PageHeader } from '../components/PageHeader';
import { RuntimeSignalStrip } from '../components/RuntimeSignalStrip';
import { LAYOUT } from '../config/layout.constants';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '../../../shared/ui/card';
import { Button } from '../../../shared/ui/button';
import { ErrorBoundary } from '../../../shared/ui/ErrorBoundary';
import { InlineAlert } from '../../../shared/ui/InlineAlert';
import { useActionDialogs } from '../../../shared/ui/ActionDialogProvider';
import type { Variant, VariantStats } from '../../../shared/api';
import { useCustomizationPage } from '../hooks/useCustomizationPage';
import { STALE_VARIANT_DAYS, DAY_MS, type WeightStatus, type StaleVariantEntry } from '../controllers/customizationController';

const getTrendGlyph = (trend?: VariantStats['trend']) => {
  if (trend === 'up') return <ArrowUpRight className="h-3 w-3 text-app-success" />;
  if (trend === 'down') return <ArrowDownRight className="h-3 w-3 text-app-danger" />;
  return <Minus className="h-3 w-3 text-app-muted-foreground" />;
};

const widthStyle = (percent: number): CSSProperties => ({ width: `${String(percent)}%` });

/**
 * Customization home page - implements OT-P0-010 (≤ 3 clicks to any customization card)
 * Shows variant list and agent customization trigger
 *
 * [REQ:ADMIN-NAV] [REQ:VARIANT-MGMT]
 */
export function Customization() {
  const { requestConfirmation } = useActionDialogs();
  const {
    activeVariants,
    archivedVariants,
    filteredActiveVariants,
    savingWeights,
    totalAssignedWeight,
    weightStatus,
    staleVariants,
    neverUpdatedVariants,
    underperformingInfo,
    attentionCandidateSlugs,
    variantAttentionReasons,
    statsBySlug,
    variantQuery,
    attentionOnly,
    loading,
    error,
    analyticsLoading,
    analyticsError,
    operationAlert,
    clearOperationAlert,
    variantListRef,
    snapshotDays,
    fetchVariants,
    handleArchive,
    handleDelete,
    persistWeight,
    setWeightDraft,
    setVariantQuery,
    setAttentionOnly,
    clearVariantFilters,
    getWeight,
    normalizeShare,
    highlightVariantInList,
    navigateToVariantEditor,
    navigateToSectionEditor,
    navigateToAgentCustomization,
    navigateToNewVariant,
    navigateToAnalytics,
    openVariantPreview,
  } = useCustomizationPage();

  const onArchive = async (slug: string) => {
    if (!await requestConfirmation({ title: 'Archive variant?', message: 'It will no longer be shown to visitors but analytics will be preserved.', danger: false })) {
      return;
    }
    await handleArchive(slug);
  };

  const onDelete = async (slug: string) => {
    if (!await requestConfirmation({ title: 'Delete variant permanently?', message: 'This action cannot be undone and all analytics data will be lost.', danger: true })) {
      return;
    }
    await handleDelete(slug);
  };

  if (loading) {
    return (
      <AdminLayout>
        <div className="flex items-center justify-center min-h-[400px]">
          <p className="text-app-muted-foreground">Loading variants...</p>
        </div>
      </AdminLayout>
    );
  }

  if (error) {
    return (
      <AdminLayout>
        <div className="rounded-xl border border-app-danger/20 bg-app-danger/10 p-4">
          <p className="text-app-danger">Error: {error}</p>
          <Button onClick={() => { void fetchVariants(); }} variant="outline" className="mt-4">
            Retry
          </Button>
        </div>
      </AdminLayout>
    );
  }

  return (
    <AdminLayout maxWidth="wide">
      <div className={LAYOUT.pageSpacing}>
        <RuntimeSignalStrip mode="compact" />

        <PageHeader
          title="Customization"
          description="Manage A/B test variants and customize landing page content. Weights are relative (0 disables; all-zero = even split)."
          icon={Palette}
          iconBgClass="bg-app-info/10"
          iconColorClass="text-app-info"
          testId="customization-header"
          actions={
            <div className="flex gap-3">
              <Button
                onClick={navigateToAgentCustomization}
                variant="outline"
                className="gap-2"
                data-testid="trigger-agent-customization"
              >
                <Sparkles className="h-4 w-4" />
                Agent Customization
              </Button>
              <Button
                onClick={navigateToNewVariant}
                className="gap-2"
                data-testid="create-variant"
              >
                <Plus className="h-4 w-4" />
                New Variant
              </Button>
            </div>
          }
        />

        <VariantFilterBar
          query={variantQuery}
          onQueryChange={setVariantQuery}
          attentionOnly={attentionOnly}
          onAttentionToggle={() => { setAttentionOnly(!attentionOnly); }}
          hasFilters={Boolean(variantQuery) || attentionOnly}
          onClearFilters={clearVariantFilters}
        />

        {/* [REQ:FAILURE-TOPOGRAPHY] Inline error alerts for variant operations */}
        {operationAlert && (
          <InlineAlert
            {...operationAlert}
            onDismiss={clearOperationAlert}
            className="mb-6"
            data-testid="customization-operation-alert"
          />
        )}

      <ErrorBoundary level="section" name="ExperienceOpsPanel">
        <ExperienceOpsPanel
          totalWeight={totalAssignedWeight}
          variantCount={activeVariants.length}
          weightStatus={weightStatus}
          staleVariants={staleVariants}
          neverUpdatedVariants={neverUpdatedVariants}
          underperforming={underperformingInfo}
          analyticsRangeDays={snapshotDays}
          onViewAnalytics={navigateToAnalytics}
          onHighlightVariant={highlightVariantInList}
          onEditSection={(slug, options) => { void navigateToSectionEditor(slug, options); }}
        />
      </ErrorBoundary>

      <VariantListSummary
        activeCount={activeVariants.length}
        archivedCount={archivedVariants.length}
        attentionCount={attentionCandidateSlugs.size}
        totalWeight={totalAssignedWeight}
        weightStatus={weightStatus}
      />

        {analyticsError && (
          <div className="mb-6 rounded-xl border border-app-warning/20 bg-app-warning/10 px-4 py-3 flex items-center gap-3 text-sm text-app-warning">
            <AlertTriangle className="h-4 w-4 text-app-warning" />
            <span>Metrics snapshot unavailable right now. Variant cards show configuration only.</span>
          </div>
        )}

        <Card className="mb-8 ${LAYOUT.card.base}">
          <CardHeader>
            <CardTitle>Live Traffic Split</CardTitle>
            <CardDescription className="text-app-muted-foreground">
              Normalized allocation across active variants. Totals above/below 100% are proportionally redistributed by the API.
            </CardDescription>
          </CardHeader>
          <CardContent>
            {activeVariants.length === 0 ? (
              <p className="text-app-muted-foreground text-sm">No active variants. Create a variant to route traffic.</p>
            ) : (
              <div className="space-y-2">
                {activeVariants.map((variant) => {
                  const weight = getWeight(variant);
                  const share = normalizeShare(weight);
                  const saving = savingWeights[variant.slug];
                  return (
                    <div
                      key={variant.slug}
                      className="flex flex-col gap-2 rounded-lg border border-app-foreground/10 bg-app-surface/40 px-3 py-2 md:flex-row md:items-center md:justify-between"
                    >
                      <div>
                        <div className="text-sm font-medium text-app-foreground">{variant.name}</div>
                        <div className="text-xs text-app-muted-foreground">
                          Weight {weight}% • Normalized {share.toFixed(1)}%
                        </div>
                      </div>
                      <div className="flex flex-1 items-center gap-3 md:justify-end">
                        <div className="w-32 h-2 rounded-full bg-app-surface overflow-hidden">
                          <div
                            className="h-2 bg-app-info transition-all"
                            style={widthStyle(Math.min(share, 100))}
                            aria-label={`Normalized share ${share.toFixed(1)}%`}
                          />
                        </div>
                        <input
                          type="range"
                          min={0}
                          max={100}
                          value={weight}
                          disabled={saving}
                          className="w-36"
                          onChange={(e) => { setWeightDraft(variant.slug, parseInt(e.target.value, 10) || 0); }}
                          onMouseUp={(e) => { void persistWeight(variant.slug, parseInt((e.target as HTMLInputElement).value, 10) || 0); }}
                          onTouchEnd={(e) => {
                            const target = e.target as HTMLInputElement;
                            void persistWeight(variant.slug, parseInt(target.value, 10) || 0);
                          }}
                          data-testid={`live-weight-slider-${variant.slug}`}
                        />
                        <div className="text-xs text-app-muted-foreground w-12 text-right">{weight}%</div>
                        {saving && <div className="text-[11px] text-app-muted-foreground">Saving…</div>}
                      </div>
                    </div>
                  );
                })}
              </div>
            )}
          </CardContent>
        </Card>

        {/* Active Variants */}
        <div className="mb-8" ref={variantListRef}>
          <div className="flex items-center justify-between mb-3">
            <h2 className="text-xl font-semibold">Active Variants</h2>
            {(variantQuery || attentionOnly) && (
              <p className="text-xs text-app-muted-foreground">Showing {filteredActiveVariants.length} of {activeVariants.length}</p>
            )}
          </div>
          {activeVariants.length === 0 ? (
            <Card className="${LAYOUT.card.base}">
              <CardContent className="text-center py-12">
                <p className="text-app-muted-foreground mb-4">No active variants yet</p>
                <Button onClick={navigateToNewVariant}>
                  Create Your First Variant
                </Button>
              </CardContent>
            </Card>
          ) : filteredActiveVariants.length === 0 ? (
            <Card className="${LAYOUT.card.base}">
              <CardContent className="text-center py-12 space-y-3">
                <p className="text-app-muted-foreground">No variants match your filters.</p>
                <Button variant="outline" size="sm" onClick={clearVariantFilters} data-testid="clear-variant-filters">
                  Reset filters
                </Button>
              </CardContent>
            </Card>
          ) : (
            <div className="grid md:grid-cols-2 lg:grid-cols-3 gap-6">
              {filteredActiveVariants.map((variant) => {
                const weight = getWeight(variant);
                const share = normalizeShare(weight);
                return (
                  <Card
                    key={variant.id}
                    className="${LAYOUT.card.base} hover:bg-app-foreground/10 transition-colors"
                    data-testid={`variant-card-${variant.slug}`}
                  >
                    <CardHeader>
                        <div className="flex items-start justify-between">
                          <div className="flex-1">
                            <CardTitle className="text-lg">{variant.name}</CardTitle>
                            <CardDescription className="text-app-muted-foreground text-sm mt-1">
                              {variant.slug}
                            </CardDescription>
                          </div>
                          <div className="flex items-center gap-1 px-2 py-1 rounded text-xs bg-app-primary/20 text-app-primary">
                          Weight: {weight}% · Norm: {share.toFixed(1)}%
                          </div>
                        </div>
                      {variant.description && (
                        <p className="text-sm text-app-muted-foreground mt-2">{variant.description}</p>
                      )}
                    </CardHeader>
                    <CardContent>
                      <VariantStatusBadges
                        slug={variant.slug}
                        lastUpdatedLabel={formatVariantUpdatedLabel(variant.updated_at)}
                        attentionReasons={variantAttentionReasons.get(variant.slug) ?? []}
                      />
                      <VariantPerformanceSummary
                        slug={variant.slug}
                        stats={statsBySlug.get(variant.slug)}
                        loading={analyticsLoading}
                      />
                      {variant.axes && (
                        <div className="flex flex-wrap gap-2 mb-4">
                          {Object.entries(variant.axes).map(([axisId, axisValue]) => (
                            <span key={axisId} className="text-xs px-2 py-1 rounded-full bg-app-primary/15 text-app-primary">
                              {axisId}: {axisValue}
                            </span>
                          ))}
                        </div>
                      )}
                      <div className="flex flex-wrap gap-2">
                        <Button
                          variant="outline"
                          size="sm"
                          aria-label={`Edit ${variant.name}`}
                          className="flex-1 gap-2"
                          onClick={() => { void navigateToSectionEditor(variant.slug); }}
                          data-testid={`edit-variant-${variant.slug}`}
                        >
                          <Edit className="h-4 w-4" />
                          Edit Presentation
                        </Button>
                        <Button variant="ghost" size="sm" aria-label={`Metadata for ${variant.name}`} onClick={() => { navigateToVariantEditor(variant.slug); }}>Metadata</Button>
                        <Button
                          variant="outline"
                          size="sm"
                          aria-label={`Preview ${variant.name}`}
                          onClick={() => { openVariantPreview(variant.slug); }}
                          data-testid={`preview-variant-${variant.slug}`}
                        >
                          <Eye className="h-4 w-4" />
                        </Button>
                        <Button
                          variant="outline"
                          size="sm"
                          aria-label={`Archive ${variant.name}`}
                          onClick={() => { void onArchive(variant.slug); }}
                          data-testid={`archive-variant-${variant.slug}`}
                        >
                          <Archive className="h-4 w-4" />
                        </Button>
                        <Button
                          variant="ghost"
                          size="sm"
                          onClick={() => { navigateToAnalytics(variant.slug); }}
                          data-testid={`variant-analytics-${variant.slug}`}
                        >
                          View Analytics
                        </Button>
                      </div>
                    </CardContent>
                  </Card>
                );
              })}
            </div>
          )}
        </div>

        {/* Archived Variants */}
        {archivedVariants.length > 0 && (
          <div>
            <h2 className="text-xl font-semibold mb-4 text-app-muted-foreground">Archived Variants</h2>
            <div className="grid md:grid-cols-2 lg:grid-cols-3 gap-6">
              {archivedVariants.map((variant) => (
                <Card
                  key={variant.id}
                  className="${LAYOUT.card.base} opacity-60"
                  data-testid={`variant-card-archived-${variant.slug}`}
                >
                  <CardHeader>
                    <CardTitle className="text-lg">{variant.name}</CardTitle>
                    <CardDescription className="text-app-muted-foreground text-sm">
                      {variant.slug} • Archived {variant.archived_at ? new Date(variant.archived_at).toLocaleDateString() : ''}
                    </CardDescription>
                  </CardHeader>
                  <CardContent>
                    {variant.axes && (
                      <div className="flex flex-wrap gap-2 mb-4">
                        {Object.entries(variant.axes).map(([axisId, axisValue]) => (
                          <span key={axisId} className="text-xs px-2 py-1 rounded-full bg-app-surface/60 text-app-muted-foreground">
                            {axisId}: {axisValue}
                          </span>
                        ))}
                      </div>
                    )}
                    <Button
                      variant="outline"
                      size="sm"
                      onClick={() => { void onDelete(variant.slug); }}
                      className="w-full gap-2 text-app-danger hover:text-app-danger"
                      data-testid={`delete-variant-${variant.slug}`}
                    >
                      <Trash2 className="h-4 w-4" />
                      Delete Permanently
                    </Button>
                  </CardContent>
                </Card>
              ))}
            </div>
          </div>
        )}
      </div>
    </AdminLayout>
  );
}

interface VariantFilterBarProps {
  query: string;
  onQueryChange: (value: string) => void;
  attentionOnly: boolean;
  onAttentionToggle: () => void;
  hasFilters: boolean;
  onClearFilters: () => void;
}

function VariantFilterBar({ query, onQueryChange, attentionOnly, onAttentionToggle, hasFilters, onClearFilters }: VariantFilterBarProps) {
  return (
    <div className="mb-8 rounded-2xl border border-app-foreground/10 bg-app-foreground/5 p-4" data-testid="variant-filter-bar">
      <div className="flex flex-col gap-4 md:flex-row md:items-center">
        <label className="relative flex-1" aria-label="Search variants">
          <Search className="pointer-events-none absolute left-4 top-1/2 h-4 w-4 -translate-y-1/2 text-app-muted-foreground" />
          <input
            type="text"
            value={query}
            onChange={(event) => { onQueryChange(event.target.value); }}
            placeholder="Search by name or slug"
            className="w-full rounded-full border border-app-foreground/10 bg-app-surface/60 py-3 pl-11 pr-4 text-sm focus:border-app-primary focus:outline-none"
            data-testid="variant-search-input"
          />
        </label>
        <div className="flex flex-wrap gap-2">
          <Button
            size="sm"
            variant={attentionOnly ? 'default' : 'outline'}
            onClick={onAttentionToggle}
            data-testid="variant-attention-filter"
          >
            Needs attention only
          </Button>
          {hasFilters && (
            <Button size="sm" variant="ghost" onClick={onClearFilters}>
              Clear filters
            </Button>
          )}
        </div>
      </div>
      <p className="mt-3 text-xs text-app-muted-foreground">
        Filters apply to the Active Variants grid. Needs attention surfaces variants that are never customized, stale for 10+ days, or currently the weakest conversion.
      </p>
    </div>
  );
}

interface VariantListSummaryProps {
  activeCount: number;
  archivedCount: number;
  attentionCount: number;
  totalWeight: number;
  weightStatus: WeightStatus;
}

function VariantListSummary({ activeCount, archivedCount, attentionCount, totalWeight, weightStatus }: VariantListSummaryProps) {
  const weightCopy = (() => {
    if (activeCount === 0) {
      return 'No active variants are routing traffic. Create one to light up the public landing.';
    }
    if (weightStatus === 'balanced') {
      return 'Traffic is fully allocated across variants. Weights are interpreted as proportions.';
    }
    if (weightStatus === 'under') {
      return `Weights sum to ${String(totalWeight)}%. API will normalize; increase weights if you want more skew.`;
    }
    if (weightStatus === 'over') {
      return `Weights exceed 100% by ${String(totalWeight - 100)}%. API normalizes, but trim to express intent.`;
    }
    return 'Assign weights to control where visitors land. 0% disables a variant.';
  })();

  return (
    <div className="mb-6 rounded-2xl border border-app-foreground/10 bg-app-foreground/5 p-4" data-testid="variant-list-summary">
      <div className="grid gap-4 text-center sm:grid-cols-2 lg:grid-cols-4">
        <div>
          <p className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">Active</p>
          <p className="text-2xl font-semibold text-app-foreground">{activeCount}</p>
        </div>
        <div>
          <p className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">Attention</p>
          <p className="text-2xl font-semibold text-app-warning">{attentionCount}</p>
        </div>
        <div>
          <p className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">Archived</p>
          <p className="text-2xl font-semibold text-app-muted-foreground">{archivedCount}</p>
        </div>
        <div>
          <p className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">Traffic assigned</p>
          <p className="text-2xl font-semibold text-app-foreground">{Math.max(0, totalWeight).toFixed(0)}%</p>
        </div>
      </div>
      <p className="mt-4 text-xs text-app-muted-foreground text-center">{weightCopy}</p>
    </div>
  );
}

interface ExperienceOpsPanelProps {
  totalWeight: number;
  variantCount: number;
  weightStatus: WeightStatus;
  staleVariants: StaleVariantEntry[];
  neverUpdatedVariants: Variant[];
  underperforming: { stats: VariantStats; variant?: Variant } | null;
  analyticsRangeDays: number;
  onViewAnalytics: (slug: string) => void;
  onHighlightVariant?: (slug?: string) => void;
  onEditSection: (slug: string, options?: { sectionId?: number; sectionType?: string }) => void;
}

function ExperienceOpsPanel({
  totalWeight,
  variantCount,
  weightStatus,
  staleVariants,
  neverUpdatedVariants,
  underperforming,
  analyticsRangeDays,
  onViewAnalytics,
  onHighlightVariant,
  onEditSection,
}: ExperienceOpsPanelProps) {
  const progressWidth = Math.max(0, Math.min(totalWeight, 100));
  const remainder = Math.max(0, Math.abs(100 - totalWeight));
  const weightMessage = (() => {
    if (variantCount === 0) {
      return 'No active variants are routing traffic. Create one to render the public landing page.';
    }
    if (weightStatus === 'balanced') {
      return 'All visitor traffic is allocated. Weights act as proportions across active variants.';
    }
    if (weightStatus === 'under') {
      return `Weights sum to ${String(totalWeight)}%. The API normalizes proportions; increase weights for clearer intent.`;
    }
    return `${String(totalWeight)}% of traffic is assigned, exceeding 100% by ${String(remainder)}%. API still normalizes; trim weights to reflect the split you want.`;
  })();
  const neverTouchedNames = neverUpdatedVariants.map((variant) => variant.name || variant.slug);
  const underperformingSlug = underperforming?.stats.variant_slug;
  const underperformingName = underperforming?.variant?.name ?? underperformingSlug;

  return (
    <Card className="mb-8 ${LAYOUT.card.base}" data-testid="experience-ops-panel">
      <CardHeader>
        <CardTitle>Experiment Ops Snapshot</CardTitle>
        <CardDescription className="text-app-muted-foreground">
          Align traffic, freshness, and optimization actions so customization and analytics flows stay connected.
        </CardDescription>
      </CardHeader>
      <CardContent>
        <div className="grid gap-6 lg:grid-cols-3">
          <div className="space-y-3">
            <p className="text-sm font-semibold text-app-muted-foreground">Traffic Allocation</p>
            <div className="text-3xl font-bold">{Math.max(0, totalWeight).toFixed(0)}%</div>
            <div className="h-2 rounded-full bg-app-foreground/5 overflow-hidden">
              <div
                className={`h-2 ${weightStatus === 'balanced' ? 'bg-app-success' : 'bg-app-warning'} transition-all`}
                style={widthStyle(progressWidth)}
              />
            </div>
            <p className="text-sm text-app-muted-foreground">{weightMessage}</p>
          </div>

          <div className="space-y-3">
            <p className="text-sm font-semibold text-app-muted-foreground">Content Freshness</p>
            {staleVariants.length === 0 && neverTouchedNames.length === 0 ? (
              <p className="text-sm text-app-muted-foreground">All active variants have been edited within the last {STALE_VARIANT_DAYS} days.</p>
            ) : (
              <div className="space-y-2">
                {staleVariants.map(({ variant, daysSinceUpdate }) => (
                  <div key={variant.slug} className="flex items-center justify-between bg-app-surface/60 border border-app-foreground/10 rounded-lg px-3 py-2">
                    <div>
                      <p className="text-sm font-medium text-app-foreground">{variant.name}</p>
                      <p className="text-xs text-app-muted-foreground">Updated {daysSinceUpdate} day{daysSinceUpdate === 1 ? '' : 's'} ago</p>
                    </div>
                    <Button
                      size="sm"
                      variant="outline"
                      onClick={() => { onEditSection(variant.slug, { sectionType: 'hero' }); }}
                    >
                      Refresh copy
                    </Button>
                  </div>
                ))}
                {neverTouchedNames.length > 0 && (
                  <div className="text-xs text-app-warning bg-app-warning/10 border border-app-warning/20 rounded-lg px-3 py-2">
                    Never customized: {neverTouchedNames.join(', ')}
                  </div>
                )}
              </div>
            )}
          </div>

          <div className="space-y-3">
            <p className="text-sm font-semibold text-app-muted-foreground">Needs Attention</p>
            {underperforming && underperformingSlug ? (
              <div className="rounded-xl border border-app-foreground/10 bg-app-surface/60 p-4 space-y-3">
                <div>
                  <p className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">Lowest conversion</p>
                  <p className="text-xl font-semibold text-app-foreground">{underperformingName}</p>
                  <p className="text-2xl font-bold text-app-danger">
                    {underperforming.stats.conversion_rate.toFixed(2)}%
                    <span className="text-xs text-app-muted-foreground ml-2">last {analyticsRangeDays} day{analyticsRangeDays === 1 ? '' : 's'}</span>
                  </p>
                </div>
                <div className="flex flex-col gap-2">
                  <Button size="sm" className="gap-2" onClick={() => { onViewAnalytics(underperformingSlug); }}>
                    Inspect analytics
                  </Button>
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() => { onEditSection(underperformingSlug, { sectionType: 'hero' }); }}
                  >
                    Tune copy
                  </Button>
                  {onHighlightVariant && (
                    <Button
                      size="sm"
                      variant="ghost"
                      onClick={() => { onHighlightVariant(underperformingSlug); }}
                      data-testid="needs-attention-focus"
                    >
                      Highlight in list
                    </Button>
                  )}
                </div>
              </div>
            ) : (
              <p className="text-sm text-app-muted-foreground">Drive traffic to gather enough data before surfacing experiment insights.</p>
            )}
          </div>
        </div>
      </CardContent>
    </Card>
  );
}

interface VariantPerformanceSummaryProps {
  slug: string;
  stats?: VariantStats;
  loading: boolean;
}

function VariantPerformanceSummary({ slug, stats, loading }: VariantPerformanceSummaryProps) {
  if (loading && !stats) {
    return (
      <div className="mb-4 rounded-lg border border-app-foreground/5 bg-app-foreground/5 p-3 text-xs text-app-muted-foreground" data-testid={`variant-performance-${slug}`}>
        Syncing analytics snapshot...
      </div>
    );
  }

  if (!stats) {
    return (
      <div className="mb-4 rounded-lg border border-app-foreground/5 bg-app-foreground/5 p-3 text-xs text-app-muted-foreground" data-testid={`variant-performance-${slug}`}>
        No analytics events captured yet. Drive traffic to see performance indicators here.
      </div>
    );
  }

  return (
    <div className="mb-4 rounded-lg border border-app-foreground/10 bg-app-surface/40 p-3" data-testid={`variant-performance-${slug}`}>
      <div className="flex items-center justify-between text-xs text-app-muted-foreground mb-2">
        <span>Last 7 days</span>
        <div className="flex items-center gap-1 capitalize text-app-muted-foreground">
          {getTrendGlyph(stats.trend)}
          <span>{stats.trend ?? 'stable'}</span>
        </div>
      </div>
      <div className="flex flex-wrap gap-4 text-sm text-app-muted-foreground">
        <div>
          <span className="font-semibold text-app-foreground">{stats.views.toLocaleString()}</span> views
        </div>
        <div>
          <span className="font-semibold text-app-foreground">{stats.conversions.toLocaleString()}</span> conversions
        </div>
        <div>
          <span className="font-semibold text-app-foreground">{stats.conversion_rate.toFixed(2)}%</span> CVR
        </div>
      </div>
    </div>
  );
}

function formatVariantUpdatedLabel(updatedAt?: string | null) {
  if (!updatedAt) {
    return 'Never customized';
  }
  const parsed = new Date(updatedAt);
  if (Number.isNaN(parsed.getTime())) {
    return 'Last updated date unavailable';
  }
  const diffMs = Date.now() - parsed.getTime();
  const diffDays = Math.max(0, Math.floor(diffMs / DAY_MS));
  if (diffDays === 0) {
    return 'Updated today';
  }
  if (diffDays === 1) {
    return 'Updated yesterday';
  }
  return `Updated ${String(diffDays)} days ago`;
}

interface VariantStatusBadgesProps {
  slug: string;
  lastUpdatedLabel: string;
  attentionReasons: string[];
}

function VariantStatusBadges({ slug, lastUpdatedLabel, attentionReasons }: VariantStatusBadgesProps) {
  return (
    <div className="mb-4 flex flex-wrap gap-2 text-xs" data-testid={`variant-status-${slug}`}>
      <span className="rounded-full border border-app-foreground/10 bg-app-surface/60 px-3 py-1 text-app-muted-foreground">{lastUpdatedLabel}</span>
      {attentionReasons.map((reason) => (
        <span key={`${slug}-${reason}`} className="rounded-full border border-app-warning/30 bg-app-warning/10 px-3 py-1 text-app-warning">
          {reason}
        </span>
      ))}
    </div>
  );
}
