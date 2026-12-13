import { Package, RefreshCw, Plus } from 'lucide-react';
import { Button } from '../../../../shared/ui/button';
import { Card, CardContent } from '../../../../shared/ui/card';
import { AdminCallout } from '../AdminCallout';
import { LAYOUT } from '../../config/layout.constants';
import { IntervalTabs, type IntervalTab } from './IntervalTabs';
import { BundleCard } from './BundleCard';
import type { BundleCatalogEntry, StripeCoupon } from '../../../../shared/api';
import type { PriceFormState, PriceFormValues } from '../../services/pricing.service';

interface PriceVerificationResult {
  status: string;
  message?: string;
}

export interface PlanDisplayManagerProps {
  mode: 'preview' | 'edit';
  bundles: BundleCatalogEntry[];
  priceForms: Record<string, PriceFormState>;
  activeTab: IntervalTab;
  onTabChange: (tab: IntervalTab) => void;
  showDemoPlaceholders: boolean;
  onToggleDemoPlaceholders: () => void;
  onReload: () => void;
  loading: boolean;
  error: string | null;
  defaultBundleKey?: string;
  // Edit-mode handlers (required in edit mode, optional in preview)
  onPriceChange: (bundleKey: string, priceId: string, field: keyof PriceFormValues, transformer?: (value: string) => string | number) => (event: React.ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) => void;
  onSavePrice: (bundleKey: string, priceId: string) => Promise<void>;
  onVerifyPrice: (bundleKey: string, priceId: string) => Promise<void>;
  onRemoveDemoPlan: (bundleKey: string, priceId: string) => void;
  onDeletePlan?: (bundleKey: string, priceId: string) => void;
  onReorderPlans?: (bundleKey: string, orderedPriceIds: string[]) => void;
  priceChecks: Record<string, PriceVerificationResult>;
  // Add plan handler
  onAddPlan?: (bundleKey: string) => void;
  // Coupon mapping props
  availableCoupons?: StripeCoupon[];
  couponMappings?: Record<string, string>; // priceID -> couponID
  onAssignCoupon?: (priceId: string, couponId: string) => Promise<{ success: boolean; error?: string }>;
  onUnassignCoupon?: (priceId: string) => Promise<{ success: boolean; error?: string }>;
  couponSaving?: boolean;
}

export function PlanDisplayManager({
  mode,
  bundles,
  priceForms,
  activeTab,
  onTabChange,
  showDemoPlaceholders,
  onToggleDemoPlaceholders,
  onReload,
  loading,
  error,
  defaultBundleKey,
  onPriceChange,
  onSavePrice,
  onVerifyPrice,
  onRemoveDemoPlan,
  onDeletePlan,
  onReorderPlans,
  priceChecks,
  onAddPlan,
  availableCoupons,
  couponMappings,
  onAssignCoupon,
  onUnassignCoupon,
  couponSaving,
}: PlanDisplayManagerProps) {
  const canAddPlan = Boolean(onAddPlan && defaultBundleKey);

  return (
    <div>
      <div className="mb-4 flex items-center justify-between">
        <h2 className="text-xl font-semibold text-app-foreground">
          {mode === 'preview' ? 'Preview' : 'Plan Display Manager'}
        </h2>
        <div className="flex items-center gap-2">
          <IntervalTabs activeTab={activeTab} onTabChange={onTabChange} />
          <Button
            variant="ghost"
            size="sm"
            onClick={onToggleDemoPlaceholders}
            className="gap-2"
          >
            {showDemoPlaceholders ? 'Hide demo placeholders' : 'Show demo placeholders'}
          </Button>
          <Button variant="ghost" size="sm" onClick={onReload} className="gap-2">
            <RefreshCw className="h-4 w-4" /> Reload catalog
          </Button>
        </div>
      </div>
      <div className="space-y-6">
        {loading && <p className="text-app-muted-foreground">Loading bundle catalog...</p>}
        {error && <AdminCallout type="error" message={error} />}
        {!loading && !error && bundles.length === 0 && (
          <Card className={LAYOUT.card.base}>
            <CardContent className="py-12 text-center">
              <div className="mx-auto mb-4 flex h-16 w-16 items-center justify-center rounded-full bg-app-surface">
                <Package className="h-8 w-8 text-app-muted-foreground" />
              </div>
              <h3 className="mb-2 text-lg font-semibold text-app-foreground">No pricing plans configured</h3>
              <p className="mb-6 max-w-md mx-auto text-sm text-app-muted-foreground">
                You don't have any pricing bundles set up yet. Enable "Show demo placeholders" to preview
                the layout with sample plans, or connect your Stripe account to create real pricing tiers.
              </p>
              <div className="flex flex-col items-center justify-center gap-3 sm:flex-row">
                {canAddPlan && (
                  <Button
                    onClick={() => onAddPlan?.(defaultBundleKey as string)}
                    className="gap-2"
                  >
                    <Plus className="h-4 w-4" />
                    Add plan
                  </Button>
                )}
                <Button
                  variant="outline"
                  onClick={onToggleDemoPlaceholders}
                  className="gap-2"
                >
                  {showDemoPlaceholders ? 'Hide demo placeholders' : 'Show demo placeholders'}
                </Button>
              </div>
            </CardContent>
          </Card>
        )}
        {!loading && !error && bundles.length > 0 && bundles.map((entry) => (
          <BundleCard
            key={entry.bundle.bundle_key}
            mode={mode}
            entry={entry}
            priceForms={priceForms}
            pricingTab={activeTab}
            includeDemoPlaceholders={showDemoPlaceholders}
            priceChecks={priceChecks}
            onPriceChange={onPriceChange}
            onSavePrice={onSavePrice}
            onVerifyPrice={onVerifyPrice}
            onRemoveDemoPlan={onRemoveDemoPlan}
            onDeletePlan={onDeletePlan}
            onReorderPlans={onReorderPlans}
            onAddPlan={onAddPlan}
            availableCoupons={availableCoupons}
            couponMappings={couponMappings}
            onAssignCoupon={onAssignCoupon}
            onUnassignCoupon={onUnassignCoupon}
            couponSaving={couponSaving}
          />
        ))}
      </div>
    </div>
  );
}
