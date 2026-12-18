import { Trash2, Tag, Clock, Infinity as InfinityIcon, Repeat, AlertTriangle, Pencil } from 'lucide-react';
import { Card, CardContent } from '../../../../shared/ui/card';
import { Button } from '../../../../shared/ui/button';
import type { StripeCoupon, CouponUsageStats } from '../../../../shared/api/billing';
import { useActionDialogs } from '../../../../shared/ui/ActionDialogProvider';

interface CouponCardProps {
  coupon: StripeCoupon;
  usageStats?: CouponUsageStats;
  onDelete: (couponId: string) => Promise<{ success: boolean; error?: string }>;
  onEdit?: (coupon: StripeCoupon) => void;
  isDeleting: boolean;
}

/**
 * Format discount amount for display
 */
function formatDiscount(coupon: StripeCoupon): string {
  if (coupon.percent_off != null) {
    return `${String(coupon.percent_off)}% off`;
  }
  if (coupon.amount_off != null) {
    const currency = (coupon.currency || 'usd').toUpperCase();
    const amount = coupon.amount_off / 100;
    return `$${amount.toFixed(2)} ${currency} off`;
  }
  return 'Unknown discount';
}

/**
 * Get duration badge info
 */
function getDurationBadge(coupon: StripeCoupon): { label: string; icon: React.ReactNode; color: string } {
  switch (coupon.duration) {
    case 'once':
      return {
        label: 'Once',
        icon: <Clock className="h-3 w-3" />,
        color: 'bg-app-primary/20 text-app-primary border-app-primary/30',
      };
    case 'repeating':
      return {
        label: `${String(coupon.duration_in_months ?? 0)} months`,
        icon: <Repeat className="h-3 w-3" />,
        color: 'bg-app-accent/20 text-app-accent border-app-accent/30',
      };
    case 'forever':
      return {
        label: 'Forever',
        icon: <InfinityIcon className="h-3 w-3" />,
        color: 'bg-app-warning/20 text-app-warning border-app-warning/30',
      };
    default:
      return {
        label: coupon.duration,
        icon: <Clock className="h-3 w-3" />,
        color: 'bg-app-surface/20 text-app-muted-foreground border-app-border/30',
      };
  }
}

/**
 * Format Unix timestamp to readable date
 */
function formatDate(timestamp: number): string {
  return new Date(timestamp * 1000).toLocaleDateString('en-US', {
    year: 'numeric',
    month: 'short',
    day: 'numeric',
  });
}

export function CouponCard({ coupon, usageStats, onDelete, onEdit, isDeleting }: CouponCardProps) {
  const { requestConfirmation } = useActionDialogs();
  const durationBadge = getDurationBadge(coupon);
  const usageCount = usageStats?.total_uses ?? 0;

  const handleDelete = async () => {
    const warning = coupon.is_intro_coupon
      ? `This coupon is configured for intro pricing (${coupon.intro_tier ?? 'unknown'} tier). Deleting it will break intro pricing for that tier. Are you sure?`
      : 'Are you sure you want to delete this coupon? This cannot be undone.';

    if (!await requestConfirmation({ title: 'Delete coupon?', message: warning, danger: true })) return;
    await onDelete(coupon.id);
  };

  return (
    <Card className="border-app-foreground/10 bg-app-surface/40 hover:bg-app-surface/60 transition-colors">
      <CardContent className="p-4">
        <div className="flex items-start justify-between gap-4">
          {/* Left section: ID, name, discount */}
          <div className="flex items-start gap-3 min-w-0 flex-1">
            <div className="p-2 rounded-lg bg-app-success/20 flex-shrink-0">
              <Tag className="h-5 w-5 text-app-success" />
            </div>
            <div className="min-w-0 flex-1">
              <div className="flex items-center gap-2 flex-wrap">
                <span className="font-mono text-sm font-medium text-app-foreground truncate">
                  {coupon.id}
                </span>
                {coupon.is_intro_coupon && (
                  <span className="inline-flex items-center gap-1 text-xs px-2 py-0.5 rounded-full bg-app-info/20 text-app-info border border-app-info/30">
                    Intro: {coupon.intro_tier}
                  </span>
                )}
                {!coupon.valid && (
                  <span className="inline-flex items-center gap-1 text-xs px-2 py-0.5 rounded-full bg-app-danger/20 text-app-danger border border-app-danger/30">
                    <AlertTriangle className="h-3 w-3" />
                    Expired
                  </span>
                )}
              </div>
              {coupon.name && (
                <p className="text-sm text-app-muted-foreground truncate mt-0.5">{coupon.name}</p>
              )}
              <p className="text-lg font-semibold text-app-success mt-1">
                {formatDiscount(coupon)}
              </p>
            </div>
          </div>

          {/* Right section: badges and actions */}
          <div className="flex flex-col items-end gap-2 flex-shrink-0">
            {/* Duration badge */}
            <span className={`inline-flex items-center gap-1 text-xs px-2 py-0.5 rounded-full border ${durationBadge.color}`}>
              {durationBadge.icon}
              {durationBadge.label}
            </span>

            {/* Action buttons */}
            <div className="flex items-center gap-1">
              {onEdit && (
                <Button
                  variant="ghost"
                  size="sm"
                  onClick={() => { onEdit(coupon); }}
                  className="text-app-muted-foreground hover:text-app-primary hover:bg-app-primary/10 h-8 w-8 p-0"
                  title="Edit coupon"
                >
                  <Pencil className="h-4 w-4" />
                </Button>
              )}
              <Button
                variant="ghost"
                size="sm"
                onClick={() => { void handleDelete(); }}
                disabled={isDeleting}
                className="text-app-muted-foreground hover:text-app-danger hover:bg-app-danger/10 h-8 w-8 p-0"
                title="Delete coupon"
              >
                <Trash2 className="h-4 w-4" />
              </Button>
            </div>
          </div>
        </div>

        {/* Bottom row: usage and metadata */}
        <div className="flex items-center gap-4 mt-3 pt-3 border-t border-app-foreground/5 text-xs text-app-muted-foreground">
          <span>
            Used: {coupon.times_redeemed}
            {coupon.max_redemptions != null && ` / ${String(coupon.max_redemptions)}`}
          </span>
          {usageCount > 0 && (
            <span className="text-app-info">
              {usageCount} local intro use{usageCount !== 1 ? 's' : ''}
            </span>
          )}
          <span>Created: {formatDate(coupon.created)}</span>
          {coupon.redeem_by != null && (
            <span className={coupon.valid ? 'text-app-muted-foreground' : 'text-app-danger'}>
              Expires: {formatDate(coupon.redeem_by)}
            </span>
          )}
        </div>
      </CardContent>
    </Card>
  );
}
