import { useMemo, useState } from 'react';
import { Check, Loader2, RefreshCw, Tag, Clock, Repeat, Infinity as InfinityIcon } from 'lucide-react';
import { Button } from '../../../../shared/ui/button';
import { Dialog } from '@vrooli/react-component-library/Dialog/1';
import { cn } from '../../../../shared/lib/utils';
import { AdminCallout } from '../AdminCallout';
import type { UseCouponImportReturn } from '../../hooks/useCouponImport';
import type { CouponImportPreviewItem } from '../../../../shared/api/billing';
import { OverlayActionBar } from '@vrooli/react-component-library/OverlayActionBar/1';

type CouponFilter = 'all' | 'active' | 'inactive' | 'assigned';
const COUPON_FILTERS: Array<{ key: CouponFilter; label: string }> = [
  { key: 'all', label: 'All' },
  { key: 'active', label: 'Active' },
  { key: 'assigned', label: 'Assigned' },
  { key: 'inactive', label: 'Inactive' },
];

interface ImportCouponModalProps {
  couponImport: UseCouponImportReturn;
}

/**
 * Format discount amount for display
 */
function formatDiscount(coupon: CouponImportPreviewItem): string {
  if (typeof coupon.percent_off === 'number' && coupon.percent_off > 0) {
    return `${String(coupon.percent_off)}% off`;
  }
  if (typeof coupon.amount_off === 'number' && coupon.amount_off > 0) {
    const currency = (coupon.currency || 'usd').toUpperCase();
    const amount = coupon.amount_off / 100;
    return `$${amount.toFixed(2)} ${currency} off`;
  }
  return 'Unknown discount';
}

/**
 * Get duration badge info
 */
function getDurationBadge(coupon: CouponImportPreviewItem): { label: string; icon: React.ReactNode; colorClass: string } {
  switch (coupon.duration) {
    case 'once':
      return {
        label: 'Once',
        icon: <Clock className="h-3 w-3" />,
        colorClass: 'bg-app-primary/20 text-app-primary border-app-primary/30',
      };
    case 'repeating':
      return {
        label: `${String(coupon.duration_in_months ?? 0)} months`,
        icon: <Repeat className="h-3 w-3" />,
        colorClass: 'bg-app-accent/20 text-app-accent border-app-accent/30',
      };
    case 'forever':
      return {
        label: 'Forever',
        icon: <InfinityIcon className="h-3 w-3" />,
        colorClass: 'bg-app-warning/20 text-app-warning border-app-warning/30',
      };
    default:
      return {
        label: 'Unknown',
        icon: null,
        colorClass: 'bg-app-surface/20 text-app-muted-foreground border-app-border/30',
      };
  }
}

export function ImportCouponModal({ couponImport }: ImportCouponModalProps) {
  const {
    isModalOpen,
    closeModal,
    preview,
    loading,
    error,
    refreshPreview,
  } = couponImport;

  const [filter, setFilter] = useState<CouponFilter>('all');

  const filteredCoupons = useMemo(() => {
    if (!preview?.coupons) return [];

    switch (filter) {
      case 'active':
        return preview.coupons.filter((c) => c.valid);
      case 'inactive':
        return preview.coupons.filter((c) => !c.valid);
      case 'assigned':
        return preview.coupons.filter((c) => c.exists_locally);
      default:
        return preview.coupons;
    }
  }, [preview, filter]);

  const stats = useMemo(() => {
    if (!preview) return { total: 0, active: 0, assigned: 0, inactive: 0 };
    return {
      total: preview.total_coupons,
      active: preview.coupons.filter((c) => c.valid).length,
      assigned: preview.existing_count,
      inactive: preview.coupons.filter((c) => !c.valid).length,
    };
  }, [preview]);

  return (
    <Dialog
      open={isModalOpen}
      onClose={closeModal}
      title="Stripe Coupons"
      description="View coupons from your Stripe account. To assign a coupon to a plan, go to the Plan Display Manager and select the coupon in the plan's Intro Coupon section."
      closeLabel="Close coupon import"
      panelClassName="max-h-[80vh] max-w-2xl"
      footer={<OverlayActionBar actions={[
        { id: 'manage-stripe', label: 'Manage in Stripe', onSelect: () => { window.open('https://dashboard.stripe.com/coupons', '_blank', 'noopener,noreferrer'); }, primary: true },
        { id: 'close', label: 'Close', onSelect: closeModal },
      ]} />}
    >

        <div className="flex-1 overflow-y-auto py-4 space-y-4">
          {loading && (
            <div className="flex items-center justify-center py-12">
              <Loader2 className="h-8 w-8 animate-spin text-app-muted-foreground" />
              <span className="ml-3 text-app-muted-foreground">Loading coupons from Stripe...</span>
            </div>
          )}

          {error && <AdminCallout type="error" message={error} />}

          {!loading && !error && preview && (
            <>
              {/* Stats bar */}
              <div className="flex items-center justify-between text-sm">
                <div className="flex items-center gap-4">
                  <span className="text-app-muted-foreground">
                    {stats.total} coupon{stats.total !== 1 ? 's' : ''} found
                  </span>
                  <span className="text-app-success">
                    {stats.active} active
                  </span>
                  {stats.assigned > 0 && (
                    <span className="text-app-primary">
                      {stats.assigned} assigned to plans
                    </span>
                  )}
                </div>
                <Button
                  variant="ghost"
                  size="sm"
                  onClick={() => { void refreshPreview(); }}
                  disabled={loading}
                  className="gap-1"
                >
                  <RefreshCw className="h-3 w-3" />
                  Refresh
                </Button>
              </div>

              {/* Filter tabs */}
              <div className="flex gap-1 p-1 bg-app-surface/50 rounded-lg w-fit">
                {COUPON_FILTERS.map(({ key, label }) => (
                  <button
                    key={key}
                    type="button"
                    onClick={() => { setFilter(key); }}
                    className={cn(
                      'px-3 py-1.5 text-xs font-medium rounded-md transition-colors',
                      filter === key
                        ? 'bg-app-surface text-app-foreground'
                        : 'text-app-muted-foreground hover:text-app-foreground'
                    )}
                  >
                    {label}
                  </button>
                ))}
              </div>

              {/* Coupon list */}
              <div className="space-y-2">
                {filteredCoupons.length === 0 ? (
                  <div className="py-8 text-center text-sm text-app-muted-foreground">
                    No coupons match the current filter.
                  </div>
                ) : (
                  filteredCoupons.map((coupon) => {
                    const duration = getDurationBadge(coupon);
                    return (
                      <div
                        key={coupon.id}
                        className={cn(
                          'p-3 rounded-lg border transition-colors',
                          coupon.valid
                            ? 'bg-app-surface/50 border-app-border/50'
                            : 'bg-app-surface/50 border-app-border/50 opacity-60'
                        )}
                      >
                        <div className="flex items-start justify-between gap-3">
                          <div className="flex-1 min-w-0">
                            <div className="flex items-center gap-2 flex-wrap">
                              <span className="font-medium text-app-foreground truncate">
                                {coupon.name || coupon.id}
                              </span>
                              {coupon.name && (
                                <code className="text-xs text-app-muted-foreground bg-app-surface px-1 rounded">
                                  {coupon.id}
                                </code>
                              )}
                              {coupon.exists_locally && (
                                <span className="inline-flex items-center gap-1 px-2 py-0.5 text-xs rounded-full bg-app-primary/20 text-app-primary border border-app-primary/30">
                                  <Check className="h-3 w-3" />
                                  Assigned
                                </span>
                              )}
                            </div>
                            <div className="flex items-center gap-3 mt-1">
                              <span className="text-sm text-app-success font-medium">
                                {formatDiscount(coupon)}
                              </span>
                              <span
                                className={cn(
                                  'inline-flex items-center gap-1 px-2 py-0.5 text-xs rounded-full border',
                                  duration.colorClass
                                )}
                              >
                                {duration.icon}
                                {duration.label}
                              </span>
                              {!coupon.valid && (
                                <span className="text-xs text-app-danger">
                                  Expired/Invalid
                                </span>
                              )}
                            </div>
                            {coupon.times_redeemed > 0 && (
                              <p className="text-xs text-app-muted-foreground mt-1">
                                {coupon.times_redeemed} redemption{coupon.times_redeemed !== 1 ? 's' : ''}
                              </p>
                            )}
                          </div>
                        </div>
                      </div>
                    );
                  })
                )}
              </div>

              {/* Info box */}
              <AdminCallout
                type="info"
                message="To assign a coupon to a plan, open the plan in the Plan Display Manager and select the coupon from the 'Intro Coupon' dropdown. The coupon will be automatically applied during checkout for eligible customers."
              />
            </>
          )}
        </div>

    </Dialog>
  );
}
